#!/usr/bin/env bash
# tools/template-update.sh — обвязка шаблона в форк (skill /upgrade): изменения путей шаблона
# (.template/paths) от версии форка (.template/version) до тега шаблона — трёхсторонним слиянием git.
#
#   make template-update                      версия форка, новые теги шаблона и их аннотации
#   make template-update TO=template/vX.Y.Z   перенести изменения до тега TO
#   make template-update TO=… FROM=<коммит>   база переноса — этот коммит шаблона
#   make template-update TO=… PATHS='<пути>'  тем же переносом — и код форка по этим путям (каталог, файл
#                                             или :(exclude)<путь>): разделы «Безопасность» и «Платформа»
#   make template-update TO=… PATHS=-         код форка не брать: аннотации интервала с этими разделами
#                                             без PATHS — отказ (после переноса движок их код не возьмёт)
#   template-update.sh --status               строка версии для make status (без сети)
#   template-update.sh --remote               теги remote template для make doctor (git ls-remote): exit 0 —
#                                             новее версии форка нет, 1 — есть или remote нет, 2 — не ответил
#   template-update.sh --annotation <тег>     вид аннотации тега для pre-push выпуска: exit 1 — абзац не с
#                                             раздела, строка вне пункта или заголовок не в формате (с образцом)
#
# Первый перенос форка идёт от коммита шаблона, из которого он создан (дерево первого коммита форка),
# следующие — от .template/version. Теги шаблона — из remote `template` (git remote add --no-tags
# template <url шаблона>, push в него закрыт: git remote set-url --push template no_push). Module path
# шаблона в Go-файлах сравнивается как module path форка. Конфликты остаются в индексе (git status —
# UU, AA); файл, которого в форке нет, и удалённый шаблоном файл, который форк менял, не трогаются
# и называются.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

fail() { echo "FAIL: $*" >&2; exit 1; }
version() { cat .template/version 2>/dev/null || true; }
latest() { git tag -l 'template/v*' --sort=-v:refname | head -1; }
# newer A B — тег B новее тега A.
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -1)" = "$2" ]; }
module() { awk '$1 == "module" { print $2; exit }'; }
# recipe — make template-update форка передаёт PATHS движку: рецепт template/v1.1.0 и раньше их молча отбрасывает.
recipe() { awk '/^template-update:/ { on = 1; next } on && /^\t/ { if (index($0, "$(PATHS)")) found = 1; next } { on = 0 } END { exit !found }' Makefile 2>/dev/null; }
golibinfra() { awk '{ for (i = 1; i < NF; i++) if ($i ~ /\/golibinfra$/ && $(i + 1) ~ /^v/) { print $(i + 1); exit } }'; }
# canon V — это репо шаблона: тег его версии V в истории и module path шаблона.
canon() {
    git rev-parse -q --verify "refs/tags/$1" >/dev/null && git merge-base --is-ancestor "$1" HEAD &&
        [ "$(git show "$1:go.mod" | module)" = "$(module <go.mod)" ]
}
# Разделы аннотации тега шаблона (docs/contributing.md § Версия обвязки); пункты кода форка — в двух из них.
sections='Breaking|Гейт|Безопасность|Обвязка|Платформа|Как обновиться' fork='Безопасность|Платформа'
# message REF — аннотация тега без подписи: подпись отделяет сам git (contents:signature).
message() {
    local all sig
    all=$(git for-each-ref --format='%(contents)' "$1") sig=$(git for-each-ref --format='%(contents:signature)' "$1")
    printf '%s\n' "${all%"$sig"}"
}

# Раздел перенос читает от строки ровно «<раздел>:» до пустой строки. Аннотация — строка тега, вступление прозой,
# дальше абзацы разделов: под строкой раздела — пункты «- …», шаги «1. …» и продолжения с отступом. Абзац не со строки
# раздела, строку вне пункта в разделе, имя раздела с отступом или маркером и похожую на заголовок строку вступления
# (имя раздела в начале — с двоеточием, другим знаком или без, — или до трёх слов с двоеточием на конце) перенос
# пропустил бы вместе с пунктами.
if [ "${1:-}" = "--annotation" ]; then
    obj=$(git rev-parse -q --verify "${2:-}^{tag}" 2>/dev/null) || fail "${2:-} — не аннотированный тег"
    ref=$(git for-each-ref --count=1 --points-at="$obj" --format='%(refname)' refs/tags/)
    [ -n "$ref" ] || fail "${2:-} — тега нет в refs/tags"
    bad=$(message "$ref" | awk -v s="$sections" '
        function bad(why) { print "  " NR ": " $0 " — " why }
        NR == 1 { next }
        /^[ \t]*$/ { open = 0; next }
        $0 ~ ("^(" s "):[ \t]*$") { open = 1; started = 1; section = 1; next }
        !open {
            open = 1; section = started; started = 1
            if (section) { bad("абзац не со строки раздела"); next }
            if (/^([ \t]|- |[0-9]+\. )/) { bad("вступление не с прозы"); next }
        }
        /^([ \t]|- )/ {
            name = $0; sub(/^[ \t]*(- )?[#*_ \t]*/, "", name); sub(/[#*_ \t]*((:|;|\.|：)[#*_ \t]*)?\r?$/, "", name)
            if (name ~ ("^(" s ")$")) { bad("имя раздела с отступом или маркером"); next }
        }
        /^([ \t]|- |[0-9]+\. )/ { next }
        section { bad("в разделе — не пункт, не шаг и не продолжение с отступом"); next }
        { line = $0; sub(/[ \t]+$/, "", line) }
        line ~ ("^[#*_ \t]*(" s ")[#*_ \t]*(:|;|\\.|：|$)") || (line ~ /(:|：)$/ && split(line, w) <= 3) {
            bad("похоже на заголовок раздела")
        }')
    [ -n "$bad" ] || exit 0
    echo "аннотация не в том виде, который читает перенос, — пункты раздела он не увидит:"
    echo "$bad"
    echo "образец (docs/contributing.md § Версия обвязки): строка тега, вступление прозой, дальше абзацы разделов —"
    echo "строка без отступа, ровно одна из"
    echo "  ${sections//|/: · }:"
    echo "а под ней пункты «- …», шаги «1. …» и продолжения с отступом до пустой строки:"
    echo "  Безопасность:"
    echo "  - <фикс вне путей шаблона: что чинит и чем грозит без него> → PATHS='<пути>'"
    exit 1
fi

if [ "${1:-}" = "--status" ]; then
    v=$(version) l=$(latest)
    if [ -z "$v" ]; then
        echo "версии обвязки нет (.template/version) — skill /upgrade"
    elif canon "$v"; then
        echo "$v +$(git rev-list --count "$v..HEAD") — канон шаблона"
    elif [ -n "$l" ] && newer "$v" "$l"; then
        echo "$v · в шаблоне новее: $l → skill /upgrade"
    elif [ -n "$l" ]; then
        echo "$v · новее известных тегов шаблона нет (теги remote — make doctor)"
    else
        echo "$v · тегов шаблона в репо нет — теги remote называет make doctor"
    fi
    exit 0
fi

# Сеть — не ошибка: ни запроса пароля, ни ожидания дольше timeout.
if [ "${1:-}" = "--remote" ]; then
    v=$(version)
    if [ -n "$v" ] && canon "$v"; then
        echo "$v — канон шаблона"
        exit 0
    fi
    git remote get-url template >/dev/null 2>&1 || {
        echo "remote template не заведён — о новых тегах шаблона не узнать: git remote add --no-tags template <url шаблона> && git remote set-url --push template no_push (skill /upgrade)"
        exit 1
    }
    deadline=()
    ! command -v timeout >/dev/null || deadline=(timeout 30)
    ssh=${GIT_SSH_COMMAND:-$(git config core.sshCommand || echo ssh)}
    tags=$(GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh -o BatchMode=yes -o ConnectTimeout=10" \
        "${deadline[@]}" git ls-remote --tags --refs template 'refs/tags/template/v*' 2>/dev/null) || {
        echo "remote template не ответил — теги шаблона не проверены"
        exit 2
    }
    l=$(sed -n 's#.*refs/tags/##p' <<<"$tags" | sort -V | tail -1)
    if [ -n "$l" ] && { [ -z "$v" ] || newer "$v" "$l"; }; then
        echo "${v:-версии обвязки нет} · в шаблоне новее: $l → skill /upgrade"
        exit 1
    fi
    echo "${v:-—} · новее тегов шаблона нет"
    exit 0
fi

TO=${1:-} FROM=${2:-} PATHS=${3:-} v=$(version)
git remote get-url template >/dev/null 2>&1 ||
    fail "нет remote template — git remote add --no-tags template <url шаблона> && git remote set-url --push template no_push (skill /upgrade)"
git fetch -q --no-tags template 'refs/tags/template/*:refs/tags/template/*'
[ -z "$TO" ] || { [[ $TO == template/v* ]] && git rev-parse -q --verify "refs/tags/$TO" >/dev/null; } ||
    fail "TO=$TO — не тег шаблона template/vX.Y.Z (список — make template-update)"
# Перенос до своей же версии её не сдвинул бы: следующий перенос повторил бы те же правки.
[ -z "$TO" ] || [ -z "$v" ] || newer "$v" "$TO" ||
    fail "TO=$TO не новее версии форка $v — перенос до тега новее (список — make template-update)"

# До первого переноса (версия та же, что в первом коммите форка) база — коммит шаблона с деревом
# первого коммита: «Use this template» копирует кончик main, а он обычно новее тега версии.
root=$(git rev-list --max-parents=0 HEAD | tail -1) tag=${TO:-$(latest)} based=""
if [ -z "$FROM" ] && [ -n "$tag" ] && [ "$(git show "$root:.template/version" 2>/dev/null || true)" = "$v" ]; then
    FROM=$(git log --format='%H %T' "$tag" | awk -v t="$(git rev-parse "$root^{tree}")" '$2 == t { print $1; exit }')
    # Форк с коммита тега своей версии: база — сам тег.
    [ -z "$FROM" ] || [ "$FROM" != "$(git rev-parse -q --verify "$v^{commit}" || true)" ] || FROM=$v
    # Форк правили до первого коммита: такого коммита шаблона нет, база — тег версии, и об этом надо знать.
    [ -n "$FROM" ] || [ -z "$v" ] ||
        based="база переноса: $v — коммита шаблона с деревом первого коммита форка нет (его правили до первого коммита): сверь итог, другая база — FROM=<коммит шаблона>"
fi
FROM=${FROM:-$v}
[ -n "$FROM" ] || fail "базы нет: ни .template/version, ни коммита шаблона с деревом первого коммита форка — FROM=<коммит шаблона> (skill /upgrade)"
git rev-parse -q --verify "$FROM^{commit}" >/dev/null || fail "FROM=$FROM: такой ревизии нет"

if [ -z "$TO" ]; then
    echo "обвязка форка: ${v:-—}"
    [ -z "$based" ] || echo "$based"
    if [ "$FROM" != "$v" ]; then
        echo "база переноса: $FROM — коммит шаблона, из которого создан форк"
        echo "форк создан не с тега: что из пунктов аннотаций ниже у него уже есть — git log --oneline $FROM..<тег>"
    fi
    last=""
    for t in $(git tag -l 'template/v*' --sort=v:refname --no-merged "$FROM"); do
        [ -z "$v" ] || newer "$v" "$t" || continue
        echo
        message "refs/tags/$t" | sed 's/^/  /'
        last=$t
    done
    [ -n "$last" ] || { echo "новее тегов шаблона нет"; exit 0; }
    echo "golibinfra: форк $(golibinfra <go.mod), шаблон на $last — $(git show "$last:go.mod" | golibinfra)"
    if recipe; then
        echo "перенос: make template-update TO=<тег> PATHS='<пути>' (или PATHS=- — без кода форка) — процедура в skill /upgrade"
    else
        echo "перенос: bash <(git show $last:scripts/tools/template-update.sh) $last \"\" '<пути>' (или '-' — без кода форка):" \
            "make template-update форка PATHS не передаёт — процедура в skill /upgrade, «Первый перенос движком тега»"
    fi
    exit 0
fi

! git merge-base --is-ancestor "$TO" "$FROM" || fail "обвязка форка уже содержит $TO (база $FROM)"
[ -z "$(git status --porcelain)" ] || fail "дерево не чистое — закоммить или спрячь (git stash -u)"

# Пункты «Безопасность» и «Платформа» аннотаций интервала — код форка вне путей шаблона. Перенос берёт его только
# вместе с обвязкой (PATHS): после переноса версия форка — TO, и код этого интервала движку уже не взять.
items=$(for t in $(git tag -l 'template/v*' --sort=v:refname --merged "$TO" --no-merged "$FROM"); do
    message "refs/tags/$t" | awk -v t="$t" -v f="$fork" '
        $0 ~ ("^(" f "):[ \t]*$") { on = 1; print "  " t " " $0; next }
        /^[ \t]*$/ || /^[^ \t-]/ { on = 0 }
        on { print "    " $0 }'
done)
if [ -z "$PATHS" ] && [ -n "$items" ]; then
    { echo "пункты кода форка до $TO (аннотации тегов):"; echo "$items"; } >&2
    fail "реши их до переноса — после него код этого интервала движок не возьмёт: PATHS='<пути>' — перенести, PATHS=- — не брать (отказ — с причиной в теле коммита)"
fi
[ "$PATHS" != - ] || PATHS=""

mapfile -t to_paths < <(git show "$TO:.template/paths" | grep -vE '^[[:space:]]*(#|$)')
mapfile -t from_gone < <(
    while IFS= read -r fp; do
        [[ -z "$fp" || "$fp" == \#* || "$fp" == ":(exclude)"* ]] && continue
        git cat-file -e "$TO:$fp" 2>/dev/null || printf '%s\n' "$fp"
    done < <(git show "$FROM:.template/paths" 2>/dev/null || true)
)
mapfile -t paths < <(printf '%s\n' "${to_paths[@]}" ${from_gone[@]+"${from_gone[@]}"} | grep -v '^$' | sort -u)
# Пути — через пробел или с новой строки: read без -d читал бы одну строку и молча терял остальные.
read -r -d '' -a extra <<<"$PATHS" || true
for p in "${extra[@]}"; do
    q=${p#:(exclude)}
    # Опечатка в пути промолчала бы: перенос без этого пути выглядит так же, как перенос без изменений в нём.
    git cat-file -e "$TO:$q" 2>/dev/null || git cat-file -e "$FROM:$q" 2>/dev/null ||
        fail "PATHS: $q — нет ни в $TO, ни в базе $FROM"
    [ "$q" = "$p" ] || continue
    # :(exclude) шаблона сильнее пути PATHS: перенос молча прошёл бы без него.
    while IFS= read -r x; do
        if [ "$q" = "$x" ] || [[ $q == "$x"/* ]]; then
            fail "PATHS: $q — путь форка: .template/paths его исключает (:(exclude)$x) — нужное из шаблона: git show $TO:<путь>"
        fi
    done < <(printf '%s\n' "${paths[@]}" | sed -n 's/^:(exclude)//p')
done
paths+=("${extra[@]}")
mapfile -t gofiles < <(git diff --no-renames --name-only "$FROM" "$TO" -- "${paths[@]}" | grep '\.go$' || true)
NEW=$(module <go.mod)

# Дерево ревизии с module path форка в Go-файлах переноса: иначе переименование импорта в форке —
# его правка, и любая правка шаблона рядом с импортом стала бы конфликтом.
tree() {
    local rev=$1 old idx f mode blob
    old=$(git show "$rev:go.mod" | module)
    if [ "$old" = "$NEW" ] || [ ${#gofiles[@]} -eq 0 ]; then
        git rev-parse "$rev^{tree}"
        return
    fi
    idx=$(git rev-parse --git-path index.template-update)
    GIT_INDEX_FILE=$idx git read-tree "$rev"
    for f in "${gofiles[@]}"; do
        mode=$(git ls-tree "$rev" -- "$f" | cut -d' ' -f1)
        [ -n "$mode" ] || continue
        blob=$(git show "$rev:$f" | sed "s#$old#$NEW#g" | git hash-object -w --stdin)
        GIT_INDEX_FILE=$idx git update-index --cacheinfo "$mode,$blob,$f"
    done
    GIT_INDEX_FILE=$idx git write-tree
    rm -f "$idx"
}
base=$(tree "$FROM") head=$(tree "$TO")

# git apply атомарен: правка файла, которого в форке нет, удаление файла, который форк менял,
# повторное создание уже идентичного симлинка или создание симлинка на удалённый форком файл
# сорвали бы перенос или оставили битый симлинк.
hash_entry() {
    if [ -L "$1" ]; then printf '%s' "$(readlink "$1")" | git hash-object --stdin
    else git hash-object -- "$1"; fi
}
mapfile -t diff_entries < <(git diff --no-renames --name-status "$base" "$head" -- "${paths[@]}")
declare -A added_paths=()
for entry in ${diff_entries[@]+"${diff_entries[@]}"}; do
    IFS=$'\t' read -r est ef <<<"$entry"
    if [ "$est" = A ]; then
        added_paths["$ef"]=1
        d=$(dirname "$ef")
        while [ "$d" != "." ] && [ "$d" != "/" ]; do
            added_paths["$d"]=1
            d=$(dirname "$d")
        done
    fi
done
absent=() kept=() excludes=()
for entry in ${diff_entries[@]+"${diff_entries[@]}"}; do
    IFS=$'\t' read -r st f <<<"$entry"
    if [ "$st" = A ]; then
        if { [ -e "$f" ] || [ -L "$f" ]; } && [ "$(hash_entry "$f")" = "$(git rev-parse "$head:$f")" ]; then
            excludes+=("--exclude=$f")
        elif [ "$(git ls-tree "$head" -- "$f" | awk '{print $1}')" = 120000 ]; then
            link_target=$(git cat-file -p "$head:$f")
            resolved=$(realpath -m --relative-to=. "$(dirname "$f")/$link_target")
            if [ ! -e "$resolved" ] && [ -z "${added_paths[$resolved]:-}" ]; then
                excludes+=("--exclude=$f")
                absent+=("$f")
            fi
        fi
    elif [ ! -e "$f" ] && [ ! -L "$f" ]; then
        excludes+=("--exclude=$f")
        [ "$st" = D ] || absent+=("$f")
    elif [ "$st" = D ] && [ "$(hash_entry "$f")" != "$(git rev-parse "$base:$f")" ]; then
        excludes+=("--exclude=$f")
        kept+=("$f")
    fi
done

patch=$(git rev-parse --git-path template-update.patch)
git diff --binary --no-renames "$base" "$head" -- "${paths[@]}" >"$patch"
if [ -s "$patch" ] && ! out=$(git apply -3 "${excludes[@]}" "$patch" 2>&1) &&
    [ -z "$(git diff --name-only --diff-filter=U)" ]; then
    echo "$out" >&2
    fail "git apply не перенёс изменения (вывод выше), дерево не тронуто"
fi
rm -f "$patch"

conflicts=$(git diff --name-only --diff-filter=U)
echo "обвязка: $FROM → $TO, файлов в индексе: $(git diff --cached --name-only | wc -l | tr -d ' ')"
[ -z "$based" ] || echo "$based"
[ ${#extra[@]} -eq 0 ] || echo "код по запросу (PATHS): ${extra[*]}"
[ -z "$items" ] || { echo "пункты кода форка до $TO — в теле коммита — перенесено или отклонено:"; echo "$items"; }
[ -z "$conflicts" ] || { echo "конфликты — разреши и git add:"; sed 's/^/  /' <<<"$conflicts"; }
[ ${#absent[@]} -eq 0 ] || { echo "нет в форке — не тронуты:"; printf '  %s\n' "${absent[@]}"; }
[ ${#kept[@]} -eq 0 ] || { echo "шаблон удалил, форк менял — реши сам:"; printf '  %s\n' "${kept[@]}"; }
echo "дальше — skill /upgrade: шаги аннотаций тегов до $TO, make gen, make check, коммит"
[ -z "$conflicts" ] && [ ${#kept[@]} -eq 0 ]
