package archtest

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/testkit/allowlist"
)

// TestDomainsAreWired: домен, не подключённый к сервису, молчит тихо — граф валиден и тесты
// зелёные, а ручки отвечают 404, подписчик не слушает. Outbox-таблицы домена в cmd/migrate
// сверяет TestBoot (cmd/api) с графом сервиса.
func TestDomainsAreWired(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	files := goFiles(t)
	for _, d := range domains(t) {
		pkg := "internal/domain/" + d
		for _, w := range []struct{ sub, in, name, why string }{
			{"module", "cmd/api", "Module", "its fx module is not in domainModules of cmd/api"},
			{"delivery/http", "cmd/api", "Register", "its HTTP operations are not registered by registerHTTP (cmd/api/http.go)"},
			{"delivery/nats", pkg + "/module", "Register", "its NATS subscriber is not invoked by its module (fx.Invoke(Register))"},
		} {
			if _, err := os.Stat(filepath.Join(root, pkg, w.sub)); err != nil {
				continue
			}
			if !refers(t, files, w.in, module+"/"+pkg+"/"+w.sub, w.name) {
				t.Errorf("domain %s: %s", d, w.why)
			}
		}
	}
}

// refers — не-тестовый код под dir обращается к pkgPath.name.
func refers(t *testing.T, files []goFile, dir, pkgPath, name string) bool {
	t.Helper()
	for _, f := range files {
		if f.test || !under(f.pkg, dir) || !slices.Contains(f.imports, pkgPath) {
			continue
		}
		file := parseGo(t, f.path)
		byName := importsByName(file)
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
				id, ok := sel.X.(*ast.Ident)
				found = found || ok && byName[id.Name] == pkgPath
			}
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// proseAllowlist — мёртвые ссылки прозы в текущем тексте.
var proseAllowlist = allowlist.List{}

// hubTargets — цели make хаба <org>/infra: проза называет их, чтобы сказать, что здесь их нет.
var hubTargets = []string{"bump", "ps", "ship"}

// notRepoSkills — /имена прозы, которые не скиллы репо: встроенные команды Claude Code и скилл
// соседнего <org>/strategy, куда проза отправляет проектировать домены.
var notRepoSkills = []string{"clear", "code-review", "security-review", "domain-deep-dive"}

// fsRoots — корни файловой системы: `/tmp`, `/app` в прозе — пути, а не скиллы.
var fsRoots = []string{"app", "bin", "dev", "etc", "home", "migrations", "mnt", "opt", "proc", "root", "run", "srv", "sys", "tmp", "usr", "var"}

// domainLayout — файлы раскладки домена (docs/reference/architecture.md): в прозе это термины, а не ссылки —
// файл есть в домене, когда есть его содержимое.
var domainLayout = []string{
	"entity.go", "dto.go", "errors.go", "events.go", "policy.go", "usecase.go", "trusted.go", "metrics.go",
	"handler.go", "view.go", "repository.go", "module.go", "adapters.go", "contract_test.go",
}

var (
	codeSpan    = regexp.MustCompile("(?s)```.*?```|`[^`\n]+`")
	makeCall    = regexp.MustCompile(`\bmake\s+([a-z][a-z0-9-]*)`)
	makeTarget  = regexp.MustCompile(`(?m)^([a-z][a-z0-9-]*):`)
	goSymbol    = regexp.MustCompile(`\.[A-Z]\w*$`)
	placeholder = regexp.MustCompile(`[<>{}*$\[\]|…]|NNNN|\.\.\.`)
	slashName   = regexp.MustCompile(`^/([a-z][a-z0-9-]*)$`)
	apiPath     = regexp.MustCompile(`^/api/[a-z0-9/_-]+$`)
	kebabName   = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	testName    = regexp.MustCompile(`^Test[A-Z0-9_]\w*$`)
	// testRef — имя теста в слове кода прозы: `-run '^TestX$'`, `TestA|TestB`, `TestX/sub`; «Test<Name>» — нет.
	testRef = regexp.MustCompile(`(?:^|[^A-Za-z0-9_<])(Test[A-Z0-9_]\w*)`)
	// fileName — файл без пути (`Makefile`, `.env.example`, `errors.go`): есть в репо под этим именем.
	fileName = regexp.MustCompile(`^(Makefile|LICENSE|Dockerfile(\.\w+)?|\.?\w[\w.-]*\.(md|go|sql|ya?ml|json|sh|py|toml|txt|mod|sum|example))$`)
	// namedBy — слово перед `имя`: rule или правило — .claude/rules/<имя>.md, skill или скилл — скилл;
	// «nolintlint-правило» — не оно.
	namedBy = regexp.MustCompile(`(?i)(^|[\s(«"])(rules?|правил\p{L}*|skills?|скилл\p{L}*)\s+$`)
	// listSep — между именами перечня после rule/skill: «правила `a`, `b` и `c`».
	listSep = regexp.MustCompile(`^(\s*,\s*((и|или)\s+)?|\s+(и|или)\s+|\s*/\s*)$`)
)

// TestProseReferencesExist: в коде прозы (CLAUDE.md, README, docs/, .claude/rules и skills) есть в репо
// make-цели, пути (от корня репо или, если первый сегмент лежит рядом с документом, — от его каталога) и
// файлы без пути, скиллы (`/имя`, skill `имя`), правила (rule `имя`, и каждое имя перечня после) и тесты
// (`TestИмя` — функция *_test.go); в тексте прозы — раздел якоря «<файл>.md § <раздел>» и «rule `имя` § <раздел>»
// (заголовок или жирная метка пункта, которые с него начинаются) и цель markdown-ссылки с её #якорем; состав
// и порог make check в CLAUDE.md — те, что в рецепте check:: Makefile. Иначе агент идёт по мёртвой ссылке, а
// инвариант с пометкой теста кажется машинным. Репо — то, что отслеживает git: локальное (test/.venv,
// неотслеживаемый файл — отказ подсказывает git add) есть не в каждом клоне. Плейсхолдеры (<d>, NNNN, *) — не
// ссылки; артефакт docs/stack/<kind>.md — по его шаблону; /имя, которое не скилл, — путь контракта openapi.json,
// встроенная команда или корень файловой системы; путь /api/… — операция openapi.json; правило с именем
// включённого линтера — его правило. Опечатку в первом сегменте пути, ссылку простым текстом вне кода и якорь
// файла, имя которого в репо не одно (README.md без пути), проверка не видит; у форка — и раздел его файла, на
// который ссылается проза шаблона (SECURITY.md переписывает de-template).
func TestProseReferencesExist(t *testing.T) {
	t.Parallel()
	proseAllowlist.Check(t, proseReferenceProblems(t, repoRoot(t), golangciEnabled(t)),
		"the prose points to a missing make target, path, file, skill, rule, test, section or link, or misstates make check")
}

func proseReferenceProblems(t *testing.T, root string, linters map[string]bool) []string {
	t.Helper()
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
	require.NoError(t, err)
	var targets []string
	for _, m := range makeTarget.FindAllStringSubmatch(string(makefile), -1) {
		targets = append(targets, m[1])
	}
	architecture, err := os.ReadFile(filepath.Join(root, "docs", "reference", "architecture.md"))
	require.NoError(t, err)
	for _, name := range domainLayout {
		require.Contains(t, string(architecture), name, "domainLayout names a file the domain layout of architecture.md does not")
	}
	files := trackedFiles(t, root)
	repo := map[string]bool{}  // файлы и каталоги (с "/" на конце) репо
	names := map[string]bool{} // имена файлов репо без пути
	for _, f := range files {
		repo[f] = true
		names[path.Base(f)] = true
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			repo[d+"/"] = true
		}
	}
	api := openAPIPaths(t, root)
	tests := testFuncs(t, root, files)
	fork := forkPruneState(t, root, files)
	skill := func(doc, name string) bool {
		return repo[".claude/skills/"+name+"/SKILL.md"] || slices.Contains(notRepoSkills, name) || fork.exemptSkill(doc, name)
	}
	var dead []string
	// Путь, которого нет в индексе git, но который есть на диске, — файл забыли добавить.
	missing := func(doc, ref, rel string) {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			ref += " (on disk, not tracked by git: git add)"
		}
		dead = append(dead, doc+": "+ref)
	}
	// У форка проза шаблона называет и разделы файлов форка (SECURITY.md, README.md переписывает de-template): их
	// сверяет самопроверка канонического репо шаблона.
	owned := templateOwned(t, root)
	anchors := sectionAnchors(t, root, files, func(doc, target string) bool { return !fork.canonical && owned(doc) && !owned(target) })
	claude, err := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	require.NoError(t, err)
	dead = append(dead, gateFacts(string(makefile), string(claude))...)
	for _, doc := range proseFiles(t, root, files) {
		data, err := os.ReadFile(filepath.Join(root, doc))
		require.NoError(t, err)
		text := string(data)
		dead = append(dead, anchors(doc, text)...)
		listKind, prevEnd := "", 0 // имя перечня после rule/skill: «правила `a`, `b`»
		for _, loc := range codeSpan.FindAllStringIndex(text, -1) {
			span := strings.Trim(text[loc[0]:loc[1]], "`")
			for _, m := range makeCall.FindAllStringSubmatch(span, -1) {
				if !slices.Contains(targets, m[1]) && !slices.Contains(hubTargets, m[1]) {
					dead = append(dead, doc+": make "+m[1])
				}
			}
			kind, listed := "", false
			if m := namedBy.FindStringSubmatch(text[max(0, loc[0]-64):loc[0]]); m != nil {
				kind = "skill"
				if word := strings.ToLower(m[2]); strings.HasPrefix(word, "rule") || strings.HasPrefix(word, "правил") {
					kind = "rule"
				}
			} else if listKind != "" && listSep.MatchString(text[prevEnd:loc[0]]) {
				kind, listed = listKind, true
			}
			listKind, prevEnd = "", loc[1]
			if kind != "" && kebabName.MatchString(span) {
				listKind = kind
				missing := kind == "rule" && !repo[".claude/rules/"+span+".md"] && !linters[span] || kind == "skill" && !skill(doc, span)
				// Имя дальше по перечню, которое называет каталог или файл репо, — не правило и не скилл:
				// «правило `comments` и `migrations`», «скилл `scaffold`, `field`».
				other := listed && (repo[span+"/"] || names[span] || names[span+".md"])
				if missing && !other {
					dead = append(dead, doc+": "+kind+" "+span)
				}
			}
			for _, word := range strings.Fields(span) {
				for _, m := range testRef.FindAllStringSubmatch(word, -1) {
					if !tests[m[1]] && !fork.exemptTest(doc) {
						dead = append(dead, doc+": "+m[1])
					}
				}
				ref := strings.TrimRight(strings.TrimLeft(word, `"'(`), `"'.,;:()`) // точка в начале — .claude
				ref, _, _ = strings.Cut(ref, ":")
				ref = strings.TrimPrefix(ref, "./")
				if placeholder.MatchString(ref) {
					continue
				}
				if m := slashName.FindStringSubmatch(ref); m != nil {
					if !skill(doc, m[1]) && !api[ref] && !slices.Contains(fsRoots, m[1]) {
						dead = append(dead, doc+": "+ref)
					}
					continue
				}
				// Путь API — операция openapi.json; у форка со снятыми доменами идентичности (целиком или без
				// verification/саморегистрации) их пути в прозе шаблона сверяются самопроверкой шаблона.
				if apiPath.MatchString(ref) {
					if !api[ref] && !fork.exemptAPI(doc, ref) {
						dead = append(dead, doc+": "+ref)
					}
					continue
				}
				if testName.MatchString(ref) {
					continue // имя теста сверено выше
				}
				top, _, isPath := strings.Cut(ref, "/")
				near := path.Join(path.Dir(doc), top) // первый сегмент рядом с документом: references/…, stack/…
				switch {
				case !isPath && fileName.MatchString(ref):
					if !names[ref] && !slices.Contains(domainLayout, ref) && !gitIgnored(t, root, ref) {
						dead = append(dead, doc+": "+ref)
					}
				case isPath && repo[top+"/"]:
					if clean := goSymbol.ReplaceAllString(ref, ""); !inRepo(repo, clean) && !fork.inPruned(doc, clean) && !gitIgnored(t, root, ref) {
						missing(doc, ref, clean)
					}
				case isPath && top != "" && top != ".." && repo[near+"/"]:
					if clean := path.Join(path.Dir(doc), goSymbol.ReplaceAllString(ref, "")); !inRepo(repo, clean) && !fork.inPruned(doc, clean) && !gitIgnored(t, root, clean) {
						missing(doc, ref, clean)
					}
				}
			}
		}
	}
	return dead
}

var (
	// sectionRef — якорь раздела: «<файл>.md § <раздел>» (имя файла и в обратных кавычках) и «rule `имя` § <раздел>».
	sectionRef = regexp.MustCompile("(?:([\\w./-]+\\.md)`?|rule `([a-z0-9-]+)`)[ \t]*\n?[ \t]*§[ \t]*\n?[ \t]*([^§\n]*)")
	// anchorEnd — где кончается имя раздела в тексте после «§».
	anchorEnd = regexp.MustCompile("[),;:.`»/(|]|\\s[—+]\\s|$")
	// sectionLabel — заголовок или жирная метка в начале строки и пункта списка: «## Готово», «- **Вход — …**».
	sectionLabel = regexp.MustCompile(`(?m)^(?:#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*|[ \t]*(?:[-*][ \t]+)?\*\*(.+?)\*\*.*)$`)
	// sectionNumber — номер в начале заголовка: «2. », «3) ».
	sectionNumber = regexp.MustCompile(`^\d+[.)]\s+`)
	// mdLink — цель markdown-ссылки «[текст](цель)».
	mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)
)

// sectionAnchors — проверка якорей и ссылок документа: строки отказа «документ: ссылка»; якорь, для которого
// foreign(документ, файл), не проверяется. Нумерованный раздел годен и с номером, и по имени.
func sectionAnchors(t *testing.T, root string, files []string, foreign func(doc, target string) bool) func(doc, text string) []string {
	t.Helper()
	tracked := map[string]bool{}
	byName := map[string][]string{} // имя .md → его пути
	for _, f := range files {
		tracked[f] = true
		if path.Ext(f) == ".md" && !isSymlink(root, f) {
			byName[path.Base(f)] = append(byName[path.Base(f)], f)
		}
	}
	labels := map[string][]string{}
	labelsOf := func(f string) []string {
		if l, ok := labels[f]; ok {
			return l
		}
		data, err := os.ReadFile(filepath.Join(root, f))
		require.NoError(t, err)
		for _, m := range sectionLabel.FindAllStringSubmatch(string(data), -1) {
			label := strings.ReplaceAll(m[1]+m[2], "`", "")
			labels[f] = append(labels[f], label)
			// Нумерованный заголовок («### 2. Поднять контекст») проза зовёт и по имени, без номера.
			if n := sectionNumber.FindStringIndex(label); n != nil {
				labels[f] = append(labels[f], label[n[1]:])
			}
		}
		return labels[f]
	}
	// targets — файлы ссылки на раздел: путь от корня или от документа, артефакт стека — его шаблон; имя без пути
	// рядом с документом или единственное в репо.
	targets := func(doc, name, rule string) []string {
		switch {
		case rule != "":
			return []string{".claude/rules/" + rule + ".md"}
		case strings.Contains(name, "/"):
			name = strings.TrimPrefix(name, "./")
			for _, f := range []string{name, path.Join(path.Dir(doc), name), "docs/stack/_templates/" + strings.TrimPrefix(name, "docs/stack/")} {
				if tracked[f] {
					return []string{f}
				}
			}
			return nil
		case tracked[path.Join(path.Dir(doc), name)]:
			return []string{path.Join(path.Dir(doc), name)}
		case len(byName[name]) == 1 || len(byName[name]) > 1 && !slices.ContainsFunc(byName[name], func(f string) bool {
			return !strings.HasPrefix(f, "docs/stack/")
		}):
			return byName[name] // артефакт стека форка и его шаблон
		}
		return nil
	}
	return func(doc, text string) []string {
		var dead []string
		for _, m := range sectionRef.FindAllStringSubmatch(text, -1) {
			files := targets(doc, m[1], m[2])
			if len(files) == 0 || foreign(doc, files[0]) {
				continue // файла нет — его ищет проверка путей, имя не одно — не видно
			}
			full := strings.Join(strings.Fields(m[3]), " ")
			// Номер раздела («§ 2. Поднять контекст») — часть имени: точка после него имя не кончает.
			number, name := "", full
			if n := sectionNumber.FindStringIndex(full); n != nil {
				number, name = full[:n[1]], full[n[1]:]
			}
			anchor := strings.TrimSpace(number + name[:anchorEnd.FindStringIndex(name)[0]])
			found := slices.ContainsFunc(files, func(f string) bool {
				return slices.ContainsFunc(labelsOf(f), func(l string) bool {
					return anchor != "" && strings.HasPrefix(l, anchor) || l != "" && strings.HasPrefix(full, l)
				})
			})
			if !found {
				dead = append(dead, doc+": "+strings.TrimSpace(m[1]+m[2])+" § "+anchor)
			}
		}
		prose := codeSpan.ReplaceAllStringFunc(text, func(s string) string {
			if strings.HasPrefix(s, "```") {
				return ""
			}
			return s
		})
		for _, m := range mdLink.FindAllStringSubmatch(prose, -1) {
			target, fragment, _ := strings.Cut(m[1], "#")
			if strings.Contains(target, ":") {
				continue // http(s), mailto — вне репо
			}
			f := doc
			if target != "" {
				f = path.Clean(path.Join(path.Dir(doc), target))
				if !tracked[f] && !tracked[strings.TrimSuffix(f, "/")+"/README.md"] && !slices.ContainsFunc(files, func(g string) bool { return under(g, f) }) {
					dead = append(dead, doc+": link "+m[1])
					continue
				}
			}
			if fragment != "" && path.Ext(f) == ".md" && !slices.ContainsFunc(labelsOf(f), func(l string) bool { return slug(l) == fragment }) {
				dead = append(dead, doc+": link "+m[1])
			}
		}
		return dead
	}
}

// slug — якорь заголовка в ссылке «#…», как его строит Gitea (sanitized_anchor_name): буквы и цифры строчными,
// серия остальных знаков между ними — один «-», по краям — ничего.
func slug(heading string) string {
	var b strings.Builder
	dash := false
	for _, r := range heading {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			dash = true
			continue
		}
		if dash && b.Len() > 0 {
			b.WriteByte('-')
		}
		dash = false
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// TestSectionAnchors: якорь «<файл>.md § раздел» и цель markdown-ссылки с #якорем сверяются с заголовками и
// метками файла; #якорь — по правилу Gitea.
func TestSectionAnchors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"b.md": "# B\n\n## Раздел — один\n\n## Что внутри\n\n### 2. Поднять контекст — сразу\n\n### 3. Чейнить — не описывай\n",
	})
	for _, tc := range []struct {
		text string
		dead bool
	}{
		{text: "[ниже](b.md#раздел-один)"},
		{text: "[ниже](b.md#раздел--один)", dead: true},
		{text: "[внутри](b.md#что-внутри)"},
		{text: "[нет](b.md#что-снаружи)", dead: true},
		{text: "`b.md` § Раздел — один"},
		{text: "`b.md` § Раздел два", dead: true},
		{text: "`b.md` § Поднять контекст"},
		{text: "`b.md` § 2. Поднять контекст"},
		{text: "`b.md` § 3. Поднять контекст", dead: true},
		{text: "`b.md` § 3. Чейнить"},
		{text: "`b.md` § 2. Несуществующий", dead: true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			t.Parallel()
			// Своя проверка у каждого случая: проверка кеширует метки файлов в map, параллельные случаи делили бы его.
			dead := sectionAnchors(t, root, []string{"a.md", "b.md"}, func(string, string) bool { return false })("a.md", tc.text)
			require.Equal(t, tc.dead, len(dead) > 0, "%v", dead)
		})
	}
}

var (
	// gateStep — эхо-строка шага рецепта check::: «→ make lint», «→ go vet …», «→ migrations-check».
	gateStep = regexp.MustCompile(`(?m)^\t@echo "→ (?:make |go )?([a-z][a-z-]*)`)
	// coverFloor — порог покрытия гейта в Makefile.
	coverFloor = regexp.MustCompile(`(?m)^override COVER_FLOOR := (\d+)$`)
	percent    = regexp.MustCompile(`(\d+)\s?%`)
)

// gateFacts — состав и порог make check, как их называет CLAUDE.md (§ Команды: «`make check` = a + b (…) + …»),
// против рецепта check:: и COVER_FLOOR Makefile: строки расхождения.
func gateFacts(makefile, claude string) []string {
	recipe := makefile[strings.Index(makefile, "\ncheck::")+1:]
	if end := strings.Index(recipe, "\n\n"); end >= 0 {
		recipe = recipe[:end]
	}
	var steps []string
	for _, m := range gateStep.FindAllStringSubmatch(recipe, -1) {
		steps = append(steps, m[1])
	}
	_, sentence, ok := strings.Cut(claude, "`make check` = ")
	if !ok || len(steps) == 0 {
		return []string{"CLAUDE.md: no «`make check` = <steps>» for the check:: recipe of Makefile (§ Команды)"}
	}
	var top strings.Builder // текст вне скобок: шаги через «+»
	depth := 0
	for i, r := range sentence {
		if depth == 0 && r == '.' && (i+1 == len(sentence) || strings.ContainsRune(" \n", rune(sentence[i+1]))) {
			sentence = sentence[:i]
			break
		}
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth == 0:
			top.WriteRune(r)
		}
	}
	var named []string
	for _, part := range strings.Split(top.String(), "+") {
		if fields := strings.Fields(part); len(fields) > 0 {
			named = append(named, fields[0])
		}
	}
	var facts []string
	if !slices.Equal(named, steps) {
		facts = append(facts, "CLAUDE.md: make check = "+strings.Join(named, " + ")+", the check:: recipe of Makefile runs "+strings.Join(steps, " + "))
	}
	if floor, claim := coverFloor.FindStringSubmatch(makefile), percent.FindStringSubmatch(sentence); floor == nil || claim == nil || floor[1] != claim[1] {
		facts = append(facts, "CLAUDE.md: the coverage floor of make check is not COVER_FLOOR of Makefile")
	}
	return facts
}

// testFuncs — функции Test… файлов *_test.go репо.
func testFuncs(t *testing.T, root string, files []string) map[string]bool {
	t.Helper()
	tests := map[string]bool{}
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, f), nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && testName.MatchString(fn.Name.Name) {
				tests[fn.Name.Name] = true
			}
		}
	}
	require.NotEmpty(t, tests)
	return tests
}

// openAPIPaths — пути контракта API (openapi.json в корне репо).
func openAPIPaths(t *testing.T, root string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "openapi.json"))
	require.NoError(t, err)
	var spec struct{ Paths map[string]json.RawMessage }
	require.NoError(t, json.Unmarshal(data, &spec))
	require.NotEmpty(t, spec.Paths, "openapi.json has no paths")
	paths := map[string]bool{}
	for p := range spec.Paths {
		paths[p] = true
	}
	return paths
}

func inRepo(repo map[string]bool, ref string) bool {
	ref = strings.TrimSuffix(ref, "/")
	if repo[ref] || repo[ref+"/"] {
		return true
	}
	// Артефакт стека docs/stack/<kind>.md появляется у форка — по шаблону _templates/<kind>.md.
	kind, ok := strings.CutPrefix(ref, "docs/stack/")
	return ok && !strings.Contains(kind, "/") && repo["docs/stack/_templates/"+kind]
}

// trackedFiles — файлы индекса git, которые есть в рабочем дереве: удалённый файл — уже не ссылка.
func trackedFiles(t *testing.T, root string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	require.NoError(t, err, "git ls-files")
	var files []string
	// Неразрешённый конфликт идёт строкой на каждую стадию индекса — подряд, git ls-files сортирует пути.
	for _, f := range slices.Compact(strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })) {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			files = append(files, f)
		}
	}
	require.NotEmpty(t, files)
	return files
}

// gitIgnored — путь исключён .gitignore: локальный, а не ссылка на репо. "/" на конце — чтобы git
// узнал игнорируемый каталог, которого нет на диске (test/.venv в свежем клоне).
func gitIgnored(t *testing.T, root, ref string) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "check-ignore", "-q", strings.TrimSuffix(ref, "/")+"/")
	cmd.Dir = root
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	require.NoError(t, err, "git check-ignore %s", ref)
	return true
}

// workDocs — рабочие документы проекта: планы и память stack-deep-dive. Они описывают и файлы,
// которых ещё нет, поэтому проверка прозы их не касается.
var workDocs = []string{".claude/plans", ".claude/skills/stack-deep-dive/state"}

// isSymlink — путь от корня репо является символической ссылкой (AGENTS.md, .agents/*): ссылка остаётся
// целью в tracked/repo, но не дублирует свой оригинал при обходе прозы и поиске единственного .md по имени.
func isSymlink(root, rel string) bool {
	info, err := os.Lstat(filepath.Join(root, rel))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// proseFiles — обычные .md репо (симлинки на них пропускаются) без рабочих документов и артефактов стека docs/stack/<kind>.md.
func proseFiles(t *testing.T, root string, files []string) []string {
	t.Helper()
	var docs []string
	for _, f := range files {
		switch {
		case path.Ext(f) != ".md", isSymlink(root, f), slices.ContainsFunc(workDocs, func(d string) bool { return under(f, d) }):
		case path.Dir(f) == "docs/stack" && f != "docs/stack/README.md":
		default:
			docs = append(docs, f)
		}
	}
	return docs
}

// canonicalIdentityDomains — домены идентичности канонического шаблона: форк с identity: own может снять
// ненужный домен (например, internal/domain/verification без почтовой верификации) и убрать его строку из
// .template/identity.
var canonicalIdentityDomains = []string{
	"internal/domain/auth",
	"internal/domain/user",
	"internal/domain/verification",
}

// onboardingOnlySkills — одноразовые скиллы онбординга: в каноническом шаблоне они обязательны, а форк после
// завершения онбординга может их удалить (в .template/paths они не входят).
var onboardingOnlySkills = []string{"init-service", "de-template"}

// canonicalIdentitySamples — файлы доменов идентичности и платформы событий канонического шаблона, на слои которых
// настроены paths: правил шаблона (.claude/rules/*.md). В каноническом шаблоне все они обязаны быть в индексе git;
// в форке образец под путём, снятым из .template/identity (или при identity: external / events: none),
// объясняет, почему glob этого слоя в правиле шаблона пустует до появления своего домена с таким слоем.
var canonicalIdentitySamples = []string{
	"internal/domain/auth/usecase.go",
	"internal/domain/user/events.go",
	"internal/domain/user/infra/outbox/outbox.go",
	"internal/domain/user/infra/postgres/repository.go",
	"internal/domain/verification/delivery/nats/handler.go",
	"internal/domain/verification/events.go",
	"internal/domain/verification/infra/outbox/outbox.go",
	"internal/platform/events/outbox.go",
	"migrations/0001_users.up.sql",
}

type pruneState struct {
	canonical     bool
	identity      string
	pruned        []string
	prunedSkills  map[string]bool
	prunedSamples []string
	tmplFiles     map[string]bool
}

func (s pruneState) inPruned(doc, ref string) bool {
	if s.canonical || !s.tmplFiles[doc] {
		return false
	}
	clean := strings.TrimSuffix(ref, "/")
	return slices.ContainsFunc(s.pruned, func(p string) bool { return under(clean, p) })
}

func (s pruneState) exemptSkill(doc, name string) bool {
	return !s.canonical && s.tmplFiles[doc] && s.prunedSkills[name]
}

func (s pruneState) exemptTest(doc string) bool {
	return !s.canonical && len(s.pruned) > 0 && s.tmplFiles[doc]
}

func (s pruneState) exemptAPI(doc, apiRef string) bool {
	if s.canonical || !s.tmplFiles[doc] {
		return false
	}
	return len(s.pruned) > 0 || s.identity != "" && strings.HasPrefix(apiRef, "/api/auth/")
}

func (s pruneState) exemptGlob(ruleDoc string, variants []string) bool {
	if s.canonical || !s.tmplFiles[ruleDoc] || len(s.prunedSamples) == 0 {
		return false
	}
	for _, v := range variants {
		for _, sample := range s.prunedSamples {
			if variantMatchesPath(v, sample) {
				return true
			}
		}
	}
	return false
}

// forkPruneState — состояние снятых доменов идентичности, событий и одноразовых скиллов онбординга у форка.
// В каноническом репо шаблона ничего не снято (pruned пуст, все canonicalIdentitySamples обязаны быть в индексе).
// У форка снятыми считаются: при identity: external — все пути .template/identity, при identity: own — пути
// идентичности шаблона, которые форк удалил из дерева и убрал из .template/identity (например,
// internal/domain/verification без почты), при events: none — пути .template/events и снятый outbox домена user,
// а также удалённые после онбординга скиллы init-service/de-template. Файлы самого форка исключений не получают.
func forkPruneState(t *testing.T, root string, files []string) pruneState {
	t.Helper()
	if canonicalRepo(t, root) {
		for _, s := range canonicalIdentitySamples {
			require.Contains(t, files, s, "canonicalIdentitySamples names %s, which is missing from the canonical template", s)
		}
		return pruneState{canonical: true}
	}
	revs := strings.Fields(git(t, root, "tag", "--list", "template/v*"))
	revs = append(revs, strings.Fields(git(t, root, "rev-list", "--max-parents=0", "HEAD"))...)
	tmplFiles := map[string]bool{}
	baseSet := map[string]bool{}
	for _, d := range canonicalIdentityDomains {
		baseSet[d] = true
	}
	for _, rev := range revs {
		for _, f := range strings.Split(git(t, root, "ls-tree", "-r", "-z", "--name-only", rev), "\x00") {
			if f != "" {
				tmplFiles[f] = true
			}
		}
		if raw, err := runIn(t, root, "git", "show", rev+":.template/identity"); err == nil {
			for line := range strings.Lines(raw) {
				if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
					baseSet[line] = true
				}
			}
		}
	}
	curIdentity := identityPathsIn(t, root)
	idChoice := identityChoice(t, root)
	var pruned []string
	addPruned := func(p string) {
		if !slices.Contains(pruned, p) {
			pruned = append(pruned, p)
		}
	}
	if idChoice == "external" {
		for _, p := range curIdentity {
			addPruned(p)
		}
		for p := range baseSet {
			addPruned(p)
		}
	} else {
		for p := range baseSet {
			if !slices.Contains(curIdentity, p) && !tracked(files, p) {
				addPruned(p)
			}
		}
	}
	if stackChoice(t, root, "messaging", "events") == "none" {
		if _, err := os.Stat(filepath.Join(root, ".template", "events")); err == nil {
			for _, p := range templatePaths(t, root, "events") {
				addPruned(p)
			}
		}
		for _, p := range []string{"internal/domain/user/events.go", "internal/domain/user/infra/outbox"} {
			if !tracked(files, p) {
				addPruned(p)
			}
		}
	}
	prunedSkills := map[string]bool{}
	for _, name := range onboardingOnlySkills {
		dir := ".claude/skills/" + name
		if !tracked(files, dir) {
			prunedSkills[name] = true
			addPruned(dir)
		}
	}
	var prunedSamples []string
	checkSample := func(s string) {
		if slices.ContainsFunc(pruned, func(p string) bool { return under(s, p) }) && !slices.Contains(prunedSamples, s) {
			prunedSamples = append(prunedSamples, s)
		}
	}
	for _, s := range canonicalIdentitySamples {
		checkSample(s)
	}
	for f := range tmplFiles {
		checkSample(f)
	}
	return pruneState{
		identity:      idChoice,
		pruned:        pruned,
		prunedSkills:  prunedSkills,
		prunedSamples: prunedSamples,
		tmplFiles:     tmplFiles,
	}
}

// variantMatchesPath — вариант glob'а из ruleGlobs ложится на путь файла или его родительский каталог,
// по тем же правилам .gitignore, что globMatches (без «/» — имя сегмента на любой глубине, «**» — ноль и более сегментов).
func variantMatchesPath(variant, file string) bool {
	variant = strings.TrimSuffix(strings.TrimPrefix(variant, "/"), "/")
	if variant == "" {
		return false
	}
	fileSegs := strings.Split(file, "/")
	if !strings.Contains(variant, "/") {
		return slices.ContainsFunc(fileSegs, func(seg string) bool {
			ok, err := path.Match(variant, seg)
			return err == nil && ok
		})
	}
	patSegs := strings.Split(variant, "/")
	for end := 1; end <= len(fileSegs); end++ {
		if matchSegments(patSegs, fileSegs[:end]) {
			return true
		}
	}
	return false
}

func matchSegments(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		return matchSegments(pat[1:], segs) || len(segs) > 0 && matchSegments(pat, segs[1:])
	}
	if len(segs) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], segs[0])
	return err == nil && ok && matchSegments(pat[1:], segs[1:])
}

// readRulesFirst — процедуры, которые пишут код или блок по правилу (каталог — каждый его .md): шагом 0 они
// читают свои правила.
var readRulesFirst = []string{
	".claude/skills/scaffold/references", ".claude/skills/triage-failure/SKILL.md", ".claude/skills/infra-handoff/SKILL.md",
}

var (
	heading1 = regexp.MustCompile(`(?m)^# .*$`)
	stepZero = regexp.MustCompile(`^\*\*Шаг 0\*\* — прочитай инструментом Read `)
	rulePath = regexp.MustCompile("`(\\.claude/rules/[a-z0-9-]+\\.md)`")
)

// TestRulesAndSkillsLoad: правило приходит в контекст после Read, Write или Edit файла под его paths: (или его
// чтения командой Bash) — первой записи нового файла оно не застаёт, поэтому процедура, которая пишет код, читает
// свои правила шагом 0; скилл зовут по name:, без него — по каталогу. Glob, который не ложится ни на один файл
// репо, правило без paths: (грузится в каждую сессию), name: не по каталогу и процедура без шага 0 ничем не
// падают: агент работает без правила, и этого никто не видит. paths: читается, как его читает Claude Code: список
// YAML или строка через запятую, «{a,b}» раскрыт, glob ложится на файл по правилам .gitignore. Glob без файлов
// репо — только локальный файл, который игнорирует git, и у форка со снятыми доменами идентичности или событиями
// (external, events: none или own без verification) — glob правила шаблона на удалённый слой (events.go,
// delivery/nats, infra/outbox), который пустует до появления своего домена с этим слоем. При наличии мультиагентной
// обвязки .agents/ каждое правило и обновляемый скилл .claude/ проброшены туда живыми симлинками, а AGENTS.md
// указывает на CLAUDE.md.
func TestRulesAndSkillsLoad(t *testing.T) {
	t.Parallel()
	for _, problem := range rulesAndSkillsProblems(t, repoRoot(t)) {
		t.Error(problem)
	}
}

func rulesAndSkillsProblems(t *testing.T, root string) []string {
	t.Helper()
	var problems []string
	// Проверяем все пути индекса git до фильтрации os.Stat: битый симлинк не должен пропадать молча.
	cmd := exec.CommandContext(t.Context(), "git", "ls-files", "-z")
	cmd.Dir = root
	rawOut, err := cmd.Output()
	require.NoError(t, err, "git ls-files")
	for _, f := range slices.Compact(strings.FieldsFunc(string(rawOut), func(r rune) bool { return r == 0 })) {
		full := filepath.Join(root, f)
		if info, lerr := os.Lstat(full); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			if _, serr := os.Stat(full); serr != nil {
				problems = append(problems, f+": broken symlink")
			}
		}
	}

	files := trackedFiles(t, root)
	fork := forkPruneState(t, root, files)
	owned := templateOwned(t, root)
	hasAgents := fork.canonical || slices.Contains(files, "AGENTS.md") || slices.ContainsFunc(files, func(f string) bool { return under(f, ".agents") })
	if hasAgents {
		if target, lerr := os.Readlink(filepath.Join(root, "AGENTS.md")); lerr != nil || target != "CLAUDE.md" || !slices.Contains(files, "AGENTS.md") {
			problems = append(problems, "AGENTS.md: must be a tracked symlink to CLAUDE.md")
		}
	}
	for _, f := range files {
		dir := path.Dir(f)
		rule := under(dir, ".claude/rules") && path.Ext(f) == ".md" // правила Claude Code ищет и в подкаталогах
		skill := path.Dir(dir) == ".claude/skills" && path.Base(f) == "SKILL.md"
		procedure := path.Ext(f) == ".md" && slices.ContainsFunc(readRulesFirst, func(p string) bool { return under(f, p) })
		if hasAgents && dir == ".claude/rules" && path.Ext(f) == ".md" {
			agentRule := ".agents/rules/" + path.Base(f)
			wantTarget := "../../" + f
			if target, lerr := os.Readlink(filepath.Join(root, agentRule)); lerr != nil || target != wantTarget || !slices.Contains(files, agentRule) {
				problems = append(problems, agentRule+": missing tracked symlink to "+wantTarget)
			}
		}
		if hasAgents && skill && (fork.canonical || owned(f)) {
			agentSkill := ".agents/skills/" + path.Base(dir)
			wantTarget := "../../" + dir
			if target, lerr := os.Readlink(filepath.Join(root, agentSkill)); lerr != nil || target != wantTarget || !slices.Contains(files, agentSkill) {
				problems = append(problems, agentSkill+": missing tracked symlink to "+wantTarget)
			}
		}
		if !rule && !skill && !procedure {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, f))
		require.NoError(t, err)
		text := strings.ReplaceAll(string(data), "\r\n", "\n") // CRLF Claude Code читает так же
		head, parsed := frontmatter(text)
		switch {
		case !parsed:
			problems = append(problems, f+": the frontmatter does not parse — Claude Code reads it neither as YAML nor with values in quotes: name:, description: and paths: are lost")
		case rule:
			globs := ruleGlobs(head["paths"])
			if len(globs) == 0 {
				problems = append(problems, f+": no paths: that Claude Code reads — the rule loads into every session; always-on text belongs in CLAUDE.md")
			}
			for _, g := range globs {
				if !globMatches(t, root, g.variants) && !fork.exemptGlob(f, g.variants) {
					problems = append(problems, f+": paths: "+strconv.Quote(g.raw)+" matches no file of the repo — the rule never loads")
				}
			}
		case skill:
			if name, ok := head["name"]; ok && !slices.Equal(name, []string{path.Base(dir)}) {
				problems = append(problems, f+": name: "+strings.Join(name, ",")+" — the skill is called by its directory, "+path.Base(dir))
			}
		}
		if !procedure {
			continue
		}
		var first string
		if loc := heading1.FindStringIndex(text); loc != nil {
			first, _, _ = strings.Cut(strings.TrimLeft(text[loc[1]:], "\n"), "\n\n")
		}
		rules := rulePath.FindAllStringSubmatch(first, -1)
		if !stepZero.MatchString(first) || len(rules) == 0 {
			problems = append(problems, f+": the paragraph under the title is not «**Шаг 0** — прочитай инструментом Read <rules>»: the procedure works without its rules")
		}
		for _, r := range rules {
			if !slices.Contains(files, r[1]) {
				problems = append(problems, f+": step 0 reads "+r[1]+", which is not in the repo")
			}
		}
	}
	return problems
}

// TestOwnIdentityWithoutVerification: все легитимные срезы идентичности и событий у форка проходят самопроверку прозы,
// правил и скиллов без ложных падений и без ослабления проверок для самого форка:
// 1) полный срез (identity: own со всеми тремя доменами auth, user, verification);
// 2) identity: external (с платформой событий и с events: none без брокера);
// 3) identity: own без домена verification и без NATS-подписчиков (delivery/nats пуст);
// 4) identity: own без verification и без брокера (events: none, сняты outbox user и internal/platform/events);
// 5) де-темплейтизированный форк, удаливший одноразовые скиллы онбординга init-service и de-template;
// при этом опечатка в glob'е правила шаблона, своё правило форка с пустым glob'ом, мёртвая ссылка в новом доке форка
// и неснятая строка .template/identity падают.
func TestOwnIdentityWithoutVerification(t *testing.T) {
	t.Parallel()
	layoutList := strings.Join(domainLayout, " ")
	setupBase := func(t *testing.T) string {
		t.Helper()
		repo := t.TempDir()
		writeFiles(t, repo, map[string]string{
			"Makefile":  "override COVER_FLOOR := 100\n\ncheck::\n\t@echo \"→ make test\"\n\ntest:\n\t@true\n",
			"CLAUDE.md": "# Guide\n\nОнбординг — `/init-service` → `/de-template`.\n\n## Команды\n\n`make check` = test (100%).\n",
			"docs/reference/architecture.md": "# Architecture\n\n" + layoutList + "\n\n" +
				"Образцы: `internal/domain/verification/delivery/nats/contract_test.go`, `internal/domain/user/events.go`, " +
				"`internal/domain/user/infra/outbox/outbox.go`, `internal/platform/events/outbox.go`, " +
				"`.claude/skills/init-service/references/prune.md`, `POST /api/auth/register`, `TestContracts`.\n",
			"openapi.json": `{"paths":{"/api/auth/login":{},"/api/auth/register":{}}}`,
			"cmd/api/api_test.go": "package api\n\nimport \"testing\"\n\nfunc TestBoot(t *testing.T) {}\n" +
				"func TestContracts(t *testing.T) {}\n",
			".template/paths":    ".template\nCLAUDE.md\n.claude/rules\n.claude/skills/plan\ndocs/reference\n",
			".template/identity": "internal/domain/auth\ninternal/domain/user\ninternal/domain/verification\n",
			".template/events":   "internal/platform/events\n",
			".claude/rules/events-and-messaging.md": "---\nname: events-and-messaging\ndescription: events\npaths:\n" +
				"  - \"internal/domain/*/events.go\"\n  - \"internal/domain/*/delivery/nats/**\"\n" +
				"  - \"internal/domain/*/infra/outbox/**\"\n---\n\n# Events\n",
			".claude/rules/infra-impact.md": "---\nname: infra-impact\ndescription: infra\npaths:\n" +
				"  - \"cmd/api/**\"\n  - \"**/events.go\"\n  - \"**/delivery/nats/**\"\n---\n\n# Infra\n",
			".claude/skills/plan/SKILL.md":                                "---\nname: plan\ndescription: plan\n---\n\n# Plan\n",
			".claude/skills/init-service/SKILL.md":                        "---\nname: init-service\ndescription: init\n---\n\n# Init\n",
			".claude/skills/init-service/references/prune.md":             "# Prune\n",
			".claude/skills/de-template/SKILL.md":                         "---\nname: de-template\ndescription: de-template\n---\n\n# De-template\n",
			"internal/platform/events/outbox.go":                          "package events\n",
			"internal/domain/auth/usecase.go":                             "package auth\n",
			"internal/domain/user/events.go":                              "package user\n",
			"internal/domain/user/infra/outbox/outbox.go":                 "package outbox\n",
			"internal/domain/verification/delivery/nats/contract_test.go": "package nats\n",
			"internal/domain/verification/events.go":                      "package verification\n",
			"internal/domain/verification/infra/outbox/outbox.go":         "package outbox\n",
		})
		git(t, repo, "init", "-q")
		commitAll(t, repo)
		return repo
	}

	setupOwnNoVerif := func(t *testing.T) string {
		t.Helper()
		repo := setupBase(t)
		git(t, repo, "rm", "-rf", "-q", "internal/domain/verification")
		writeFiles(t, repo, map[string]string{
			"docs/stack/auth.md":  "---\nid: stack.auth\nkind: auth\nname: auth\nstatus: stable\nidentity: own\n---\n",
			".template/identity":  "internal/domain/auth\ninternal/domain/user\n",
			"openapi.json":        `{"paths":{"/api/auth/login":{}}}`,
			"cmd/api/api_test.go": "package api\n\nimport \"testing\"\n\nfunc TestBoot(t *testing.T) {}\n",
		})
		commitAll(t, repo)
		return repo
	}

	t.Run("full slice with all identity domains", func(t *testing.T) {
		t.Parallel()
		fork := setupBase(t)
		writeFiles(t, fork, map[string]string{
			"docs/stack/auth.md": "---\nid: stack.auth\nkind: auth\nname: auth\nstatus: stable\nidentity: own\n---\n",
		})
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})

	t.Run("external identity with and without events", func(t *testing.T) {
		t.Parallel()
		fork := setupBase(t)
		git(t, fork, "rm", "-rf", "-q", "internal/domain/auth", "internal/domain/user", "internal/domain/verification")
		writeFiles(t, fork, map[string]string{
			"docs/stack/auth.md":          "---\nid: stack.auth\nkind: auth\nname: auth\nstatus: stable\nidentity: external\n---\n",
			"openapi.json":                `{"paths":{"/api/orders":{}}}`,
			"cmd/api/api_test.go":         "package api\n\nimport \"testing\"\n\nfunc TestBoot(t *testing.T) {}\n",
			"internal/domain/orders/u.go": "package orders\n",
		})
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))

		git(t, fork, "rm", "-rf", "-q", "internal/platform/events")
		writeFiles(t, fork, map[string]string{
			"docs/stack/messaging.md": "---\nid: stack.messaging\nkind: messaging\nname: messaging\nstatus: stable\nevents: none\n---\n",
		})
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})

	t.Run("own without verification and NATS subscribers", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})

	t.Run("own without verification and without broker", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		git(t, fork, "rm", "-rf", "-q", "internal/domain/user/events.go", "internal/domain/user/infra/outbox", "internal/platform/events")
		writeFiles(t, fork, map[string]string{
			"docs/stack/messaging.md": "---\nid: stack.messaging\nkind: messaging\nname: messaging\nstatus: stable\nevents: none\n---\n",
		})
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})

	t.Run("de-templated fork without onboarding skills", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		git(t, fork, "rm", "-rf", "-q", ".claude/skills/init-service", ".claude/skills/de-template")
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})

	t.Run("typo in template rule glob still fails", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		writeFiles(t, fork, map[string]string{
			".claude/rules/infra-impact.md": "---\nname: infra-impact\ndescription: infra\npaths:\n" +
				"  - \"cmd/api/**\"\n  - \"**/delivry/nats/**\"\n---\n\n# Infra\n",
		})
		commitAll(t, fork)
		problems := rulesAndSkillsProblems(t, fork)
		require.Len(t, problems, 1)
		require.Contains(t, problems[0], `**/delivry/nats/**`)
	})

	t.Run("fork own rule with empty delivery/nats glob fails", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		writeFiles(t, fork, map[string]string{
			".claude/rules/orders.md": "---\nname: orders\ndescription: orders\npaths:\n" +
				"  - \"internal/domain/orders/delivery/nats/**\"\n---\n\n# Orders\n",
		})
		commitAll(t, fork)
		problems := rulesAndSkillsProblems(t, fork)
		require.Len(t, problems, 1)
		require.Contains(t, problems[0], `.claude/rules/orders.md`)
	})

	t.Run("fork own prose with dead refs fails", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		writeFiles(t, fork, map[string]string{
			"docs/orders.md": "# Orders\n\nDead: `internal/domain/verification/usecase.go`, `/api/auth/register`, `TestContracts`.\n",
		})
		commitAll(t, fork)
		dead := proseReferenceProblems(t, fork, nil)
		require.ElementsMatch(t, []string{
			"docs/orders.md: internal/domain/verification/usecase.go",
			"docs/orders.md: /api/auth/register",
			"docs/orders.md: TestContracts",
		}, dead)
	})

	t.Run("verification left in .template/identity without delivery/nats fails", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		writeFiles(t, fork, map[string]string{
			".template/identity": "internal/domain/auth\ninternal/domain/user\ninternal/domain/verification\n",
		})
		commitAll(t, fork)
		problems := rulesAndSkillsProblems(t, fork)
		require.Len(t, problems, 2)
		require.Contains(t, problems[0], "delivery/nats/**")
	})

	t.Run("fork adds its own NATS subscriber", func(t *testing.T) {
		t.Parallel()
		fork := setupOwnNoVerif(t)
		writeFiles(t, fork, map[string]string{
			"internal/domain/orders/delivery/nats/handler.go": "package nats\n",
		})
		commitAll(t, fork)
		require.Empty(t, rulesAndSkillsProblems(t, fork))
		require.Empty(t, proseReferenceProblems(t, fork, nil))
	})
}

// frontmatter — шапка .md между строками «---»: ключ верхнего уровня → значение после «ключ:» и пункты его
// списка (блочного «- …» или flow «[a, b]», и в несколько строк) без кавычек и комментариев YAML. Шапку, которую
// YAML не разберёт, Claude Code читает второй раз, взяв в кавычки значение «ключ: …» верхнего уровня со знаком
// YAML (paths: **/*.go); false — не разобрал и так (пункт «- **/*.go»): шапки у файла для него нет. Без шапки —
// nil, true.
func frontmatter(text string) (map[string][]string, bool) {
	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return nil, true
	}
	for i, line := range lines[1:] {
		if strings.TrimRight(line, " \t") == "---" {
			if keys, ok := yamlHead(lines[1:i+1], false); ok {
				return keys, true
			}
			return yamlHead(lines[1:i+1], true)
		}
	}
	return nil, true // шапка не закрыта — это не шапка
}

var (
	// topValue — «ключ: значение» верхнего уровня, как его видит второй разбор шапки Claude Code.
	topValue = regexp.MustCompile(`^([a-zA-Z_-]+):\s+(\S.*)$`)
	// yamlSign — знаки, из-за которых Claude Code при втором разборе берёт значение в кавычки.
	yamlSign = regexp.MustCompile("[{}\\[\\]*&#!|>%@`]|: ")
)

// yamlHead — ключи строк шапки; false — YAML её не разберёт (и незакрытый flow-список). second — второй разбор
// Claude Code: значение «ключ: …» верхнего уровня без кавычек и не разбираемый flow-список, со знаком YAML, — строка
// как есть ([**/*.go] — glob-класс одного символа); незакрытый «[» он берёт в кавычки, и строки списка под ним ломают
// разбор.
func yamlHead(lines []string, second bool) (map[string][]string, bool) {
	keys := map[string][]string{}
	key, flow := "", ""
	for _, raw := range lines {
		if m := topValue.FindStringSubmatch(strings.TrimRight(raw, " \t")); second && m != nil {
			v := m[2]
			if !quoted(v) && !flowArray(v) && yamlSign.MatchString(v) {
				if strings.HasPrefix(v, "[") && !strings.HasSuffix(v, "]") {
					return nil, false
				}
				key = m[1]
				keys[key] = append(keys[key], v)
				continue
			}
		}
		line := strings.TrimRight(yamlUncomment(raw), " \t")
		item := strings.TrimSpace(line)
		var values []string
		switch {
		case flow != "":
			if flow += " " + item; !strings.HasSuffix(flow, "]") {
				continue
			}
			values, flow = splitFlow(flow[1:len(flow)-1]), ""
		case item == "":
		case strings.HasPrefix(item, "- ") && key != "":
			values = append(values, item[2:])
		case line[0] != ' ' && line[0] != '\t':
			k, v, _ := strings.Cut(line, ":")
			key, v = strings.TrimSpace(k), strings.TrimSpace(v)
			switch {
			case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
				values = splitFlow(v[1 : len(v)-1])
			case strings.HasPrefix(v, "["):
				flow = v
			case v != "":
				values = append(values, v)
			}
		}
		for _, v := range values {
			s, ok := yamlScalar(v)
			if !ok {
				return nil, false
			}
			keys[key] = append(keys[key], s)
		}
	}
	return keys, flow == ""
}

// flowArray — flow-список YAML, который разбирается: каждый пункт — строка YAML.
func flowArray(v string) bool {
	if !strings.HasPrefix(v, "[") || !strings.HasSuffix(v, "]") {
		return false
	}
	for _, item := range splitFlow(v[1 : len(v)-1]) {
		if _, ok := yamlScalar(item); !ok {
			return false
		}
	}
	return true
}

// quoted — значение YAML в кавычках.
func quoted(v string) bool {
	return len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'')
}

// yamlUncomment — строка без комментария YAML: «#» в начале или после пробела, вне кавычек.
func yamlUncomment(line string) string {
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}
	return line
}

// yamlScalar — значение без кавычек YAML: «"…"» с \" и \\ или «'…'» с удвоенной кавычкой. ok=false — без
// кавычек значение начинается со знака YAML (якорь, словарь, тег): строкой его YAML не прочтёт.
func yamlScalar(s string) (string, bool) {
	s = strings.TrimSpace(s)
	switch {
	case len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"':
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s[1 : len(s)-1]), true
	case len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'':
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), true
	}
	return s, s == "" || strings.IndexByte("*&!{}@`", s[0]) < 0
}

// splitFlow — пункты flow-списка YAML «a, "b"» между запятыми вне кавычек.
func splitFlow(s string) []string {
	var parts []string
	var quote byte
	from := 0
	for i := 0; i <= len(s); i++ {
		switch {
		case i == len(s) || s[i] == ',' && quote == 0:
			if part := strings.TrimSpace(s[from:i]); part != "" {
				parts = append(parts, part)
			}
			from = i + 1
		case quote != 0 && s[i] == quote:
			quote = 0
		case quote == 0 && (s[i] == '"' || s[i] == '\''):
			quote = s[i]
		}
	}
	return parts
}

// splitBraces — glob'ы строки paths: между запятыми вне «{…}», как делит Claude Code.
func splitBraces(s string) []string {
	var parts []string
	depth, from := 0, 0
	for i := 0; i <= len(s); i++ {
		switch {
		case i == len(s) || s[i] == ',' && depth == 0:
			if part := strings.TrimSpace(s[from:i]); part != "" {
				parts = append(parts, part)
			}
			from = i + 1
		case s[i] == '{':
			depth++
		case s[i] == '}':
			depth--
		}
	}
	return parts
}

// ruleGlob — glob paths: как написан и его варианты для сверки.
type ruleGlob struct {
	raw      string
	variants []string
}

var braceGroup = regexp.MustCompile(`^([^{]*)\{([^}]+)\}(.*)$`)

// ruleGlobs — glob'ы paths:, как их читает Claude Code: пункт списка и строка делятся по запятым вне «{…}»,
// «{a,b}» раскрыт, «/**» на конце снят. nil — paths: нет или он из одних «**»: правило грузится всегда.
func ruleGlobs(values []string) []ruleGlob {
	var globs []ruleGlob
	always := true
	for _, value := range values {
		for _, raw := range splitBraces(value) {
			g := ruleGlob{raw: raw}
			for todo := []string{raw}; len(todo) > 0; {
				s := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				if m := braceGroup.FindStringSubmatch(s); m != nil {
					for alt := range strings.SplitSeq(m[2], ",") {
						todo = append(todo, m[1]+strings.TrimSpace(alt)+m[3])
					}
				} else if s = strings.TrimSuffix(s, "/**"); s != "" {
					g.variants = append(g.variants, s)
					always = always && s == "**"
				}
			}
			if len(g.variants) > 0 {
				globs = append(globs, g)
			}
		}
	}
	if always {
		return nil
	}
	return globs
}

// globMatches — вариант glob'а ложится на файл индекса git по правилам .gitignore (без «/» — на любой глубине,
// как у Claude Code) или называет локальный файл, который игнорирует git.
func globMatches(t *testing.T, root string, variants []string) bool {
	t.Helper()
	args := []string{"ls-files", "--cached", "--ignored"}
	for _, v := range variants {
		args = append(args, "--exclude="+v)
		// Литерал — путь от корня репо: ведущий «/» лишь привязывает его к корню, «..» — за пределами репо.
		lit := strings.TrimPrefix(v, "/")
		if !strings.ContainsAny(v, "*?[!") && lit != ".." && !strings.HasPrefix(lit, "../") && gitIgnored(t, root, lit) {
			return true
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	require.NoError(t, err, "git ls-files %v", variants)
	return len(out) > 0
}

// TestNolintNamesEnabledLinters: //nolint выключенного линтера ничего не глушит, а nolintlint
// ловит неиспользуемую директиву только у включённого — мёртвая прошла бы молча.
func TestNolintNamesEnabledLinters(t *testing.T) {
	t.Parallel()
	enabled := golangciEnabled(t)
	for _, f := range goFiles(t) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(repoRoot(t), f.path), nil, parser.ParseComments)
		require.NoError(t, err)
		for _, group := range file.Comments {
			for _, c := range group.List {
				for _, name := range nolintNames(c.Text) {
					if !enabled[name] {
						t.Errorf("%s:%d: //nolint:%s — the linter is off in .golangci.yml, the directive silences nothing", f.path, fset.Position(c.Pos()).Line, name)
					}
				}
			}
		}
	}
}

var nolintDirective = regexp.MustCompile(`^nolint( |:|$)`)

// nolintNames — линтеры директивы по разбору golangci-lint: ведущие «/» и пробелы, регистр и
// пробелы у имён не важны, после второго «//» — пояснение. nil — не директива или директива на
// все линтеры (её запрещает nolintlint).
func nolintNames(comment string) []string {
	text := strings.TrimLeft(comment, "/ ")
	if !nolintDirective.MatchString(text) || !strings.HasPrefix(text, "nolint:") {
		return nil
	}
	text, _, _ = strings.Cut(strings.TrimPrefix(text, "nolint:"), "//")
	var names []string
	for item := range strings.SplitSeq(text, ",") {
		switch name := strings.ToLower(strings.TrimSpace(item)); name {
		case "all":
			return nil
		case "":
		default:
			names = append(names, name)
		}
	}
	return names
}

// golangciEnabled — линтеры и форматтеры, включённые конфигом гейта, по ответу самого
// golangci-lint: проверка не повторяет его правила default и enable.
func golangciEnabled(t *testing.T) map[string]bool {
	t.Helper()
	enabled := map[string]bool{}
	for _, kind := range []string{"linters", "formatters"} {
		cmd := exec.CommandContext(t.Context(), "golangci-lint", kind, "--json", "--config", ".golangci.yml")
		cmd.Dir = repoRoot(t)
		out, err := cmd.Output()
		require.NoError(t, err, "golangci-lint %s --json (pinned golangci-lint ставит make setup)", kind)
		var list struct{ Enabled []struct{ Name string } }
		require.NoError(t, json.Unmarshal(out, &list))
		for _, l := range list.Enabled {
			enabled[l.Name] = true
		}
	}
	require.NotEmpty(t, enabled, "golangci-lint reports no enabled linters")
	return enabled
}

func TestNolintNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		comment string
		want    []string
	}{
		{"//nolint:errcheck // reason", []string{"errcheck"}},
		{"//nolint: depguard // reason", []string{"depguard"}},
		{"//nolint:forbidigo, depguard", []string{"forbidigo", "depguard"}},
		{"//nolint:a,,b", []string{"a", "b"}},
		{"// nolint:ErrCheck", []string{"errcheck"}},
		{"/// nolint:gosec", []string{"gosec"}},
		{"//nolint", nil},
		{"//nolint:all", nil},
		{"//nolint:errcheck,all", nil},
		{"//nolintlint:errcheck", nil},
		{"// see //nolint:depguard", nil},
		{"/* nolint:depguard */", nil},
	} {
		t.Run(tc.comment, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, nolintNames(tc.comment))
		})
	}
}

// TestStatusInfraTouch: секция == Infra-touch == make status зовёт INFRA-HANDOFF по существу, без шума: правка
// строки переменной .env.example, образа и выпущенной миграции (есть в последнем теге релиза или обвязки — и под
// старым именем переименования) — да; комментарий, невыпущенная миграция без эффекта и тесты — нет. Сигнал уже
// правила infra-impact: он подсказывает, решает правило.
func TestStatusInfraTouch(t *testing.T) {
	t.Parallel()
	status := readFiles(t, repoRoot(t), "scripts/tools/status.sh")
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, repo string)
		want []string // строки сигнала; пусто — none
	}{
		{name: "comment in .env.example", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{".env.example": "# переменная FOO — другой комментарий\nFOO=1\n"})
		}},
		{name: "variable in .env.example", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{".env.example": "# переменная FOO\nFOO=2\n"})
		}, want: []string{".env.example"}},
		{name: "variable in .env.example, in the index only", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{".env.example": "# переменная FOO\nFOO=2\n"})
			git(t, repo, "add", ".env.example")
			writeFiles(t, repo, map[string]string{".env.example": "# переменная FOO\nFOO=1\n"})
		}, want: []string{".env.example"}},
		{name: "image", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"Dockerfile": "FROM scratch\nUSER 65532\n"})
		}, want: []string{"Dockerfile"}},
		{name: "config", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"internal/platform/config/config.go": "package config\n\nvar A = 2\n"})
		}, want: []string{"internal/platform/config/config.go"}},
		{name: "config test only", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"internal/platform/config/config_test.go": "package config\n\nvar B = 2\n"})
		}},
		{name: "unreleased migration", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"migrations/0002_b.up.sql": "CREATE TABLE b (id int, name text);\n"})
		}},
		{name: "released migration", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"migrations/0001_a.up.sql": "CREATE TABLE a (id bigint);\n"})
		}, want: []string{"migrations/0001_a.up.sql (выпущена: v0.1.0)"}},
		{name: "released migration renamed", edit: func(t *testing.T, repo string) {
			git(t, repo, "mv", "migrations/0001_a.up.sql", "migrations/0003_a.up.sql")
		}, want: []string{"migrations/0001_a.up.sql (выпущена: v0.1.0)"}},
		{name: "new migration with effect", edit: func(t *testing.T, repo string) {
			writeFiles(t, repo, map[string]string{"migrations/0003_c.up.sql": "-- infra-handoff: backfill\nUPDATE a SET id = id;\n"})
		}, want: []string{"migrations/0003_c.up.sql"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFiles(t, repo, status)
			writeFiles(t, repo, map[string]string{
				".env.example":                            "# переменная FOO\nFOO=1\n",
				"Dockerfile":                              "FROM scratch\n",
				"internal/platform/config/config.go":      "package config\n\nvar A = 1\n",
				"internal/platform/config/config_test.go": "package config\n\nvar B = 1\n",
				"migrations/0001_a.up.sql":                "CREATE TABLE a (id int);\n",
				"migrations/0001_a.down.sql":              "DROP TABLE a;\n",
			})
			git(t, repo, "init", "-q")
			commitAll(t, repo)
			git(t, repo, "tag", "-a", "v0.1.0", "-m", "release v0.1.0")
			writeFiles(t, repo, map[string]string{"migrations/0002_b.up.sql": "CREATE TABLE b (id int);\n", "migrations/0002_b.down.sql": "DROP TABLE b;\n"})
			commitAll(t, repo)
			tc.edit(t, repo)
			out, err := runIn(t, repo, "bash", "scripts/tools/status.sh")
			require.NoError(t, err, out)
			_, section, _ := strings.Cut(out, "== Infra-touch ==\n")
			section, _, _ = strings.Cut(section, "\n\n")
			if len(tc.want) == 0 {
				require.Equal(t, "none", section)
				return
			}
			var hits []string
			for line := range strings.Lines(section) {
				if hit, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "  "); ok {
					hits = append(hits, hit)
				}
			}
			require.Equal(t, tc.want, hits, section)
		})
	}
}
