package archtest

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// identityPaths — пути доменов идентичности из .template/identity: проект с внешней идентичностью их
// удаляет (prune).
func identityPaths(t *testing.T) []string {
	t.Helper()
	return identityPathsIn(t, repoRoot(t))
}

func identityPathsIn(t *testing.T, root string) []string {
	t.Helper()
	return templatePaths(t, root, "identity")
}

// templatePaths — пути списка .template/<name>: строки без комментариев.
func templatePaths(t *testing.T, root, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".template", name))
	require.NoError(t, err)
	var paths []string
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			paths = append(paths, line)
		}
	}
	require.NotEmpty(t, paths, ".template/%s lists no paths", name)
	return paths
}

// identityExternal — docs/stack/auth.md выбрал внешнюю идентичность: домены идентичности удалены по решению.
func identityExternal(t *testing.T) bool {
	t.Helper()
	return identityChoice(t, repoRoot(t)) == "external"
}

// identityChoice — значение identity во frontmatter docs/stack/auth.md; "" — стек не спроектирован.
func identityChoice(t *testing.T, root string) string {
	t.Helper()
	return stackChoice(t, root, "auth", "identity")
}

// eventsPaths — пути платформы событий из .template/events: сервис без событий их удаляет.
func eventsPaths(t *testing.T) []string {
	t.Helper()
	return templatePaths(t, repoRoot(t), "events")
}

// eventsNone — docs/stack/messaging.md выбрал сервис без событий (events: none): платформа событий удалена по
// решению.
func eventsNone(t *testing.T) bool {
	t.Helper()
	return stackChoice(t, repoRoot(t), "messaging", "events") == "none"
}

// stackChoice — значение key во frontmatter docs/stack/<kind>.md; "" — артефакта или решения нет.
func stackChoice(t *testing.T, root, kind, key string) string {
	t.Helper()
	f, err := os.Open(filepath.Join(root, "docs", "stack", kind+".md"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	scanner := bufio.NewScanner(f)
	for fences := 0; fences < 2 && scanner.Scan(); {
		line := strings.TrimSpace(scanner.Text())
		if line == "---" {
			fences++
		} else if value, ok := strings.CutPrefix(line, key+":"); ok && fences == 1 {
			return strings.TrimSpace(value)
		}
	}
	require.NoError(t, scanner.Err())
	return ""
}

// TestIdentityPaths: строка .template/identity без файлов — домен идентичности, который prune оставил бы.
// У проекта с внешней идентичностью путей нет — prune их удалил.
func TestIdentityPaths(t *testing.T) {
	t.Parallel()
	if identityExternal(t) {
		return
	}
	files := trackedFiles(t, repoRoot(t))
	for _, p := range identityPaths(t) {
		if !slices.ContainsFunc(files, func(f string) bool { return under(f, p) }) {
			t.Errorf(".template/identity: %q is not a tracked file or directory", p)
		}
	}
}

// outboxkitPath — кит outbox: у сервиса без событий его не знает ни один файл кода, как и natskit и клиент NATS.
const outboxkitPath = golibinfra + "/outboxkit"

// TestEventsPaths: строка .template/events без файлов — платформа событий, которую сервис без событий удалил бы. Решение
// events: none (docs/stack/messaging.md) исполняется на этапе 4 /init-service тем же коммитом, что снятие доменов
// идентичности (при identity: external — полный prune .template/identity, при identity: own без верификации — снятие
// internal/domain/verification и outbox домена user): пока они на месте, пути платформы событий — тоже; после их
// снятия путей .template/events нет, и код не знает natskit, outboxkit и клиент NATS — решение держит код, а не проза.
func TestEventsPaths(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	files := trackedFiles(t, root)
	decided := eventsDecided(files, identityPaths(t), identityChoice(t, root), eventsNone(t))
	for _, problem := range eventsPathProblems(files, eventsPaths(t), decided) {
		t.Error(problem)
	}
	if !decided {
		return
	}
	for _, f := range goFiles(t) {
		for _, imp := range f.imports {
			if !f.test && eventsImport(imp) {
				t.Errorf("%s imports %s, while docs/stack/messaging.md says events: none", f.path, imp)
			}
		}
	}
}

// eventsDecided — решение events: none исполнено: при identity: own домен verification убран и из дерева, и из
// .template/identity; иначе — в дереве files нет ни одного пути .template/identity.
func eventsDecided(files, identity []string, idChoice string, none bool) bool {
	if !none {
		return false
	}
	if idChoice == "own" {
		const verif = "internal/domain/verification"
		return !slices.Contains(identity, verif) && !tracked(files, verif)
	}
	return !slices.ContainsFunc(identity, func(p string) bool { return tracked(files, p) })
}

// eventsPathProblems — пути .template/events, которые расходятся с деревом files: при исполненном решении путь есть,
// без него — нет.
func eventsPathProblems(files, events []string, decided bool) []string {
	var problems []string
	for _, p := range events {
		switch on := tracked(files, p); {
		case decided && on:
			problems = append(problems, fmt.Sprintf(".template/events: %q is tracked, while docs/stack/messaging.md says events: none and the identity domains are pruned", p))
		case !decided && !on:
			problems = append(problems, fmt.Sprintf(".template/events: %q is not a tracked file or directory", p))
		}
	}
	return problems
}

// eventsImport — импорт платформы событий: natskit, outboxkit и его подпакеты, клиент NATS.
func eventsImport(imp string) bool {
	return imp == natskitPath || under(imp, outboxkitPath) || under(imp, "github.com/nats-io")
}

// tracked — p есть в дереве files: файл или каталог.
func tracked(files []string, p string) bool {
	return slices.ContainsFunc(files, func(f string) bool { return under(f, p) })
}

// Решение events: none судит дерево только после этапа 4 /init-service (при external — полный prune доменов
// идентичности, при own — снятие verification): до него пути платформы событий на месте, после — их нет; без решения —
// на месте всегда.
func TestEventsDecision(t *testing.T) {
	t.Parallel()
	identity := []string{"internal/domain/user", "internal/domain/verification"}
	ownIdentity := []string{"internal/domain/user"}
	events := []string{"internal/platform/events"}
	before := []string{"internal/domain/user/usecase.go", "internal/domain/verification/usecase.go", "internal/platform/events/outbox.go"}
	ownDone := []string{"internal/domain/user/usecase.go", "cmd/api/main.go"}
	ownForgotPlatform := []string{"internal/domain/user/usecase.go", "internal/platform/events/outbox.go"}
	pruned := []string{"internal/platform/events/outbox.go"}
	done := []string{"cmd/api/main.go"}
	for _, tc := range []struct {
		name     string
		files    []string
		identity []string
		idChoice string
		none     bool
		decided  bool
		problems int
	}{
		{name: "events kept", files: before, identity: identity, idChoice: "external"},
		{name: "events kept, platform lost", files: done, identity: identity, idChoice: "external", problems: 1},
		{name: "none before prune", files: before, identity: identity, idChoice: "external", none: true},
		{name: "none, pruned in the same commit", files: done, identity: identity, idChoice: "external", none: true, decided: true},
		{name: "none, pruned without the checklist", files: pruned, identity: identity, idChoice: "external", none: true, decided: true, problems: 1},
		{name: "own identity, none before verification removal", files: before, identity: identity, idChoice: "own", none: true},
		{name: "own identity, none after verification and events removal", files: ownDone, identity: ownIdentity, idChoice: "own", none: true, decided: true},
		{name: "own identity, none forgot platform removal", files: ownForgotPlatform, identity: ownIdentity, idChoice: "own", none: true, decided: true, problems: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			decided := eventsDecided(tc.files, tc.identity, tc.idChoice, tc.none)
			require.Equal(t, tc.decided, decided)
			require.Len(t, eventsPathProblems(tc.files, events, decided), tc.problems)
		})
	}
	for imp, want := range map[string]bool{
		natskitPath: true, outboxkitPath + "/pgstore": true, "github.com/nats-io/nats.go": true,
		golibinfra + "/httpkit": false, "github.com/nats-iox/x": false,
	} {
		require.Equal(t, want, eventsImport(imp), imp)
	}
}

// TestPruneNamesIdentityDependents: файл вне доменов идентичности, который знает их пакеты, prune правит —
// процедура (references/prune.md скилла init-service) называет каждый такой файл, иначе после неё сборка
// упала бы на файле, которого она не знает. При identity: own prune не будет — проверки нет.
func TestPruneNamesIdentityDependents(t *testing.T) {
	t.Parallel()
	for _, e := range unnamedIdentityDependents(t, repoRoot(t), goFiles(t)) {
		t.Error(e)
	}
}

// TestIdentityDependents: адаптер нового домена к user по port.md процедура prune называет там, где prune
// возможен, — в шаблоне и у форка без решения или с внешней идентичностью; при identity: own — нет.
func TestIdentityDependents(t *testing.T) {
	t.Parallel()
	adapter := goFile{
		path: "internal/domain/order/module/adapters.go", pkg: "internal/domain/order/module",
		imports: []string{"context", module + "/internal/domain/order", module + "/internal/domain/user"},
	}
	refusal := adapter.path + " imports " + module + "/internal/domain/user of the identity domains"
	for name, tc := range map[string]struct {
		identity string // identity во frontmatter docs/stack/auth.md; "" — артефакта нет
		prune    string // строка процедуры prune
		refused  bool
	}{
		"template":              {refused: true},
		"undecided stack":       {identity: "<own|external>", refused: true},
		"external identity":     {identity: "external", refused: true},
		"own identity":          {identity: "own"},
		"named in the prune":    {prune: "- `" + adapter.path + "` — порт order к user."},
		"another file in prune": {prune: "- `internal/domain/order/module/module.go`", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := map[string]string{
				".template/identity":                              "# домены идентичности\ninternal/domain/user\n",
				".claude/skills/init-service/references/prune.md": "# prune\n\n" + tc.prune + "\n",
			}
			if tc.identity != "" {
				files["docs/stack/auth.md"] = "---\nid: stack.auth\nkind: auth\nname: auth\nstatus: stable\nidentity: " + tc.identity + "\n---\n"
			}
			writeFiles(t, root, files)
			found := unnamedIdentityDependents(t, root, []goFile{adapter})
			if !tc.refused {
				require.Empty(t, found)
				return
			}
			require.Len(t, found, 1)
			require.Contains(t, found[0], refusal)
		})
	}
}

// unnamedIdentityDependents — файлы вне доменов идентичности, которые знают их пакеты, а процедура prune
// их не называет. Проекту со своей идентичностью prune не нужен: его домены берут user, как любой другой.
func unnamedIdentityDependents(t *testing.T, root string, files []goFile) []string {
	t.Helper()
	if identityChoice(t, root) == "own" {
		return nil
	}
	prune, err := os.ReadFile(filepath.Join(root, ".claude", "skills", "init-service", "references", "prune.md"))
	if errors.Is(err, os.ErrNotExist) && !canonicalRepo(t, root) {
		bundle := identityPathsIn(t, root)
		inBundle := func(p string) bool { return slices.ContainsFunc(bundle, func(b string) bool { return under(p, b) }) }
		if !slices.ContainsFunc(files, func(f goFile) bool { return inBundle(f.path) }) {
			return nil
		}
	}
	require.NoError(t, err)
	bundle := identityPathsIn(t, root)
	inBundle := func(p string) bool { return slices.ContainsFunc(bundle, func(b string) bool { return under(p, b) }) }
	var found []string
	for _, f := range files {
		if inBundle(f.path) || strings.Contains(string(prune), "`"+f.path+"`") {
			continue
		}
		for _, imp := range f.imports {
			if pkg, ok := strings.CutPrefix(imp, module+"/"); ok && inBundle(pkg) {
				found = append(found, f.path+" imports "+imp+" of the identity domains: name it in the prune procedure (.claude/skills/init-service/references/prune.md)")
				break
			}
		}
	}
	return found
}

// canonicalOrigin — origin канонического репо шаблона.
var canonicalOrigin = regexp.MustCompile(`(?i)[:/]stit-core/go-backend-template(\.git)?/?$`)

// canonicalRepo — origin репо — канонический шаблон; origin нет — не он.
func canonicalRepo(t *testing.T, root string) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "config", "--get", "remote.origin.url")
	cmd.Dir = root
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	require.NoError(t, err, "git config --get remote.origin.url")
	return canonicalOrigin.MatchString(strings.TrimSpace(string(out)))
}

// templateOwned — путь принадлежит шаблону: его называет .template/paths и не исключает «:(exclude)».
func templateOwned(t *testing.T, root string) func(rel string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".template", "paths"))
	require.NoError(t, err)
	var owned, excluded []string
	for line := range strings.Lines(string(data)) {
		switch line = strings.TrimSpace(line); {
		case line == "", strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, ":(exclude)"):
			excluded = append(excluded, strings.TrimPrefix(line, ":(exclude)"))
		default:
			owned = append(owned, line)
		}
	}
	return func(rel string) bool {
		in := func(p string) bool { return under(rel, p) }
		return slices.ContainsFunc(owned, in) && !slices.ContainsFunc(excluded, in)
	}
}

// TestCanonicalTemplate: в каноническом репо шаблона (origin — stit-core/go-backend-template) module path —
// шаблона, артефактов стека нет: de-template и prune разрушили бы шаблон, identity: own сняло бы с его кода
// проверку prune, а готовый стек следующий форк получил бы вместо своего — гейт его онбординга был бы зелёным
// без проектирования. С ними гейт красный, и pre-push их не отправит. У форка origin свой — ему можно.
func TestCanonicalTemplate(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	if !canonicalRepo(t, root) {
		return
	}
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	mod := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(gomod)
	require.NotNil(t, mod, "go.mod has no module line")
	require.True(t, strings.HasSuffix(string(mod[1]), "/stit-core/go-backend-template"),
		"origin is the canonical template, but go.mod says module %s: de-template runs on a fork, never on the template", mod[1])
	artifacts, err := filepath.Glob(filepath.Join(root, "docs", "stack", "*.md"))
	require.NoError(t, err)
	artifacts = slices.DeleteFunc(artifacts, func(p string) bool { return filepath.Base(p) == "README.md" })
	require.Empty(t, artifacts, "origin is the canonical template, but docs/stack holds stack artifacts (identity in auth.md among them): the stack is designed in a fork, never in the template")
}

// TestStackValidator: шаблоны stack как есть — заглушки, de-template развернул бы из них пустой фундамент:
// со status: stable валидатор отвергает каждую секцию и невыбранную идентичность. Заглушка вместо решения
// (TBD, TODO или FIXME словом — с хвостом или без, прочерк, многоточие, вопросы, таблица без строк или из
// одних заглушек, одни подзаголовки) — тоже пустая секция; слово, которое с них начинается, — нет.
// Артефакты с решениями вместо плейсхолдеров проходят и --stable (вход de-template).
func TestStackValidator(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	script := filepath.Join(root, "scripts", "tools", "validate-stack-doc.sh")
	require.FileExists(t, script) // скрипт читает bash: без этого кеш go test не видит его правок
	templates, err := filepath.Glob(filepath.Join(root, "docs", "stack", "_templates", "*.md"))
	require.NoError(t, err)
	require.Len(t, templates, 8, "eight stack kinds")
	texts := map[string]string{}
	sections := 0
	for _, p := range templates {
		data, err := os.ReadFile(p)
		require.NoError(t, err)
		text := strings.Replace(string(data), "\nstatus: draft\n", "\nstatus: stable\n", 1)
		sections += strings.Count(text, "\n## ")
		texts[filepath.Base(p)] = text
	}
	stack := func(t *testing.T, fill func(string) string) string {
		t.Helper()
		dir := t.TempDir()
		for name, text := range texts {
			writeFiles(t, dir, map[string]string{name: fill(text)})
		}
		return dir
	}

	out, err := runIn(t, root, "bash", script, stack(t, func(text string) string { return text }))
	require.Error(t, err, out)
	require.Equal(t, sections, strings.Count(out, "пуста (status=stable"), "every section of an unchanged template is empty:\n%s", out)
	require.Contains(t, out, "auth.md: frontmatter.identity")

	// events — решение только messaging и только none (допускается и при external, и при own без verification/outbox);
	// без поля — сервис с событиями.
	decided := func(text, file, line string) string {
		if !strings.Contains(text, "\nname: "+strings.TrimSuffix(file, ".md")+"\n") {
			return text
		}
		return strings.Replace(text, "\nstatus: stable\n", "\nstatus: stable\n"+line+"\n", 1)
	}
	for _, tc := range []struct {
		identity, file, line, want string // want "" — валидатор поле пускает
	}{
		{identity: "external", file: "messaging.md", line: "events: none"},
		{identity: "own", file: "messaging.md", line: "events: none"},
		{identity: "external", file: "messaging.md", line: "events: some", want: "messaging.md: frontmatter.events"},
		{identity: "external", file: "auth.md", line: "events: none", want: "auth.md: frontmatter.events"},
	} {
		dir := stack(t, func(text string) string {
			text = strings.Replace(fillStackTemplate(text, "Решение архитектора."), "\nidentity: own\n", "\nidentity: "+tc.identity+"\n", 1)
			return decided(text, tc.file, tc.line)
		})
		out, err := runIn(t, root, "bash", script, dir)
		if tc.want == "" {
			require.NoError(t, err, "%s %s with identity %s:\n%s", tc.file, tc.line, tc.identity, out)
			continue
		}
		require.Error(t, err, out)
		require.Contains(t, out, tc.want)
	}

	for _, tc := range []struct {
		fill   string // строка вместо каждого плейсхолдера
		stable bool
	}{
		{fill: "Решение архитектора.", stable: true},
		{fill: "— не публикует: событий у сервиса нет", stable: true},
		{fill: "- `cmd/api` — HTTP и outbox", stable: true},
		{fill: "| Env | Тип |\n|---|---|\n| `PG_DSN` | строка |", stable: true},
		{fill: "Todoist — внешний трекер задач", stable: true},
		{fill: "TODO-лист в продукте не используется", stable: true},
		{fill: "TBD"},
		{fill: "_TBD_"},
		{fill: "- TBD."},
		{fill: "TBD: уточнить позже"},
		{fill: "(TBD)"},
		{fill: "- [ ] TBD"},
		{fill: "> TBD"},
		{fill: "**TODO**: заполнить позже"},
		{fill: "FIXME"},
		{fill: "—"},
		{fill: "..."},
		{fill: "???"},
		{fill: "- <заполнить>"},
		{fill: "| Env | Тип |\n|---|---|\n"}, // пустая строка: два плейсхолдера подряд — две таблицы, а не одна
		{fill: "| Env | Тип |\n|---|---|\n| TBD | TBD |\n"},
		{fill: "### Подсекция"},
	} {
		t.Run(tc.fill, func(t *testing.T) {
			t.Parallel()
			out, err := runIn(t, root, "bash", script, "--stable", stack(t, func(text string) string { return fillStackTemplate(text, tc.fill) }))
			if tc.stable {
				require.NoError(t, err, "a decision is content: %q\n%s", tc.fill, out)
				return
			}
			require.Error(t, err, out)
			require.Equal(t, sections, strings.Count(out, "пуста (status=stable"), "a stub is no decision: %q\n%s", tc.fill, out)
		})
	}
}

// fillStackTemplate — шаблон стека, где каждый плейсхолдер (от строки с `<` до строки, которая кончается `>`)
// заменён строкой fill, а идентичность — своя.
func fillStackTemplate(text, fill string) string {
	var b strings.Builder
	inside := false
	for line := range strings.Lines(text) {
		trimmed := strings.TrimSpace(line)
		switch {
		case inside:
			inside = !strings.HasSuffix(trimmed, ">")
		case strings.HasPrefix(trimmed, "<"):
			inside = !strings.HasSuffix(trimmed, ">")
			b.WriteString(fill + "\n")
		case strings.HasPrefix(trimmed, "identity:"):
			b.WriteString("identity: own\n")
		default:
			b.WriteString(line)
		}
	}
	return b.String()
}
