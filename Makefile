.PHONY: help test lint vet build fmt fmt-check check gen gen-check migrate-up migrate-down e2e e2e-smoke new-domain status map search release setup doctor template-update plan-check validate-stack-docs local-deps-up local-deps-down test-int test-fuzz test-bench cover-check mutate tidy

# Release-вычисления (image-path host/org, lockstep tag) self-contained в
# scripts/release.sh — выводятся там из `git remote get-url origin`, чтобы
# шаблон работал без правки при форке в `<client-org>/<service>`.

# Один словарь для агента: `make <verb>`. Concise-by-default; FORMAT=detailed
# или VERBOSE=1 → полный вывод (test/lint/build). Passthrough-аргументы
# идут через A= (status/plan-check) / Q=,P= (search) / NAME=,AGG= (new-domain) /
# VERSION= (release) / TO=,FROM=,PATHS= (template-update).

# Окружение оболочки вызывающего до рецептов не доходит: файл автозапуска bash (`exit 0` в нём — и шаг
# «прошёл»), опции (SHELLOPTS=noexec — скрипт читается, но не исполняется) и экспортированные функции с
# именами команд шага. Шаги-скрипты гейта — bash: снятое здесь им не достаётся.
unexport BASH_ENV ENV SHELLOPTS BASHOPTS CDPATH GLOBIGNORE $(filter BASH_FUNC_%,$(.VARIABLES))

help: ## сгруппированный список команд
	@awk 'BEGIN {FS = ":.*## "} \
		/^##@ / {printf "\n\033[1m%s\033[0m\n", substr($$0, 5); next} \
		/^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

##@ LOOP
# test/lint/build: concise-by-default (scripts/tools/* за make). FORMAT=detailed или
# VERBOSE=1 — полный вывод (у build VERBOSE=1 — сырой go build). PKG= — подмножество
# (default ./...). Без cgo test.sh идёт без -race и пишет WARN. make check эти переменные
# не читает — гейт всегда проверяет всё дерево.
DETAIL = $(if $(or $(VERBOSE),$(filter detailed,$(FORMAT))),--format=detailed)

test: ## Юнит-тесты без Docker (PKG=./x/... FORMAT=detailed)
	@bash scripts/tools/test.sh $(DETAIL) $(PKG)

test-int: ## Юнит + integration (testcontainers, нужен Docker) — шаг make check; по всему дереву — и профиль покрытия (PKG= FORMAT=)
	@bash scripts/tools/test.sh --integration $(DETAIL) $(PKG)

lint: ## golangci-lint concise (PKG=./x/... FORMAT=detailed)
	@bash scripts/tools/lint.sh $(DETAIL) $(PKG)

vet: ## go vet с тегом integration по всему дереву — шаг make check и pre-commit
	@go vet -tags=integration ./...

# Шаг build собирает всё дерево без тегов — как образ собирает cmd/*: остальные шаги гейта видят код с
# тегом integration.
build: ## Сборка всего дерева без тегов, как образ (go build ./...; VERBOSE=1 — сырой вывод)
	@if [ -n "$(VERBOSE)" ]; then \
		go build ./...; \
	else \
		out=$$(go build ./... 2>&1) && echo "OK: build ./... без тегов" \
		  || { echo "$$out" | head -20; echo "FAIL: build"; exit 1; }; \
	fi

# Правила gofumpt — с -extra, как у шага lint (.golangci.yml: extra-rules), и порядок тегов tagalign (golangci-lint
# --fix): make fmt чинит всё, что требует гейт и что можно править машинно.
fmt: ## gofumpt -extra и порядок тегов tagalign (golangci-lint --fix) по Go-коду репо
	@bash scripts/tools/fmt.sh

fmt-check: ## Проверка форматирования без мутации дерева (gate)
	@bash scripts/tools/fmt.sh --check

# Шаги гейта не видят PKG, VERBOSE и FORMAT ни из окружения, ни из командной строки и читают этот же
# Makefile: -f вызывающего в под-make не переходит, а GNUmakefile make прочёл бы первым.
GATE = $(MAKE) -f Makefile --no-print-directory PKG= VERBOSE= FORMAT=

# Цели, список makefile'ов и переменные командной строки под-make задаёт сам make. MAKECMDGOALS из командной
# строки, окружения или makefile'а, прочитанного раньше, выключил бы отказы гейта ниже (они включаются по цели),
# MAKEFILE_LIST из командной строки — сверку makefile'ов, MAKEOVERRIDES не от make дошёл бы до под-make шагов
# их переменными командной строки (SHELL=/bin/true — шаг не исполняется; в GNU Make 4.3 сам make при наличии
# аргументов командной строки выставляет MAKEOVERRIDES=${-*-command-variables-*-} с origin environment): с такими
# переменными Makefile не читается ни для какой цели.
override gate_makeoverrides := $${-*-command-variables-*-}
override gate_forged := $(if $(filter-out default undefined,$(origin MAKECMDGOALS)),MAKECMDGOALS) \
	$(if $(filter command% environment% override,$(origin MAKEFILE_LIST)),MAKEFILE_LIST) \
	$(if $(or $(filter-out default undefined environment,$(origin MAKEOVERRIDES)),$(filter-out $(gate_makeoverrides),$(value MAKEOVERRIDES)),$(filter-out $(gate_makeoverrides),$(shell printf '%s' "$${MAKEOVERRIDES-}"))),MAKEOVERRIDES)
ifneq (,$(strip $(gate_forged)))
$(error make не запускается с переменной $(strip $(gate_forged)) — её задаёт сам make)
endif

# make check не запускается там, где сказал бы «clean», не проверив всё: -i и -k глушат ошибки шагов,
# -n/-q/-t их не выполняют, -p печатает рецепты, -j пускает чужой рецепт рядом, подмена переменных
# гейта (и --eval до чтения Makefile) меняет шаги, makefile, прочитанный раньше этого, подменяет
# рецепт, GOFLAGS (из env или go env -w) — go test и vet, API_TEST_MAIN_ARGS — перезапуск тестов
# cmd/api в main. Отказ — дважды: при чтении Makefile по цели (с -n, -q и -t рецепт не исполняется) и
# первой строкой рецепта — когда прочитаны все makefile'ы и какой бы целью до рецепта ни дошли
# (--eval 'x: check'). override — чтобы guard не выключался своей же переменной.
override gate_bad = $(strip $(foreach f,i k n p q t,$(if $(findstring $f,$(firstword -$(MAKEFLAGS))),-$f)) \
	$(if $(filter -j%,$(MAKEFLAGS)),-j) $(if $(filter --eval=%,$(MAKEFLAGS)),--eval) \
	$(filter-out $(abspath Makefile),$(abspath $(MAKEFILE_LIST))) \
	$(foreach v,MAKE SHELL .SHELLFLAGS MAKEFILES GATE DETAIL API_TEST_MAIN_ARGS GOFLAGS,$(if $(filter command% environment% override,$(origin $v)),$v=…)) \
	$(if $(shell go env GOFLAGS),GOFLAGS=$(shell go env GOFLAGS)))
override gate_refuse = $(if $(gate_bad),$(error make check не запускается с $(gate_bad) — запусти просто make check))
ifneq (,$(filter check,$(MAKECMDGOALS)))
$(gate_refuse)
endif

# Второй makefile (make -f Makefile -f extra.mk, MAKEFILES) подменил бы гейт. Рецепт check — правило «::»:
# чужое «check:» — ошибка разбора, чужое «check::» идёт после этого, а его первая строка повторяет отказы,
# когда прочитаны все makefile'ы, — до первого шага гейта и при любых флагах make. Профиль покрытия —
# только этого прогона: coverage.out прежнего снят до шагов, и cover-check без test-int не читает чужой.
check:: ## Канонический gate (pre-push) по всему дереву; состав — CLAUDE.md § Команды
	$(gate_refuse)
	@rm -f coverage.out
	@echo "→ make fmt-check"
	@$(GATE) fmt-check
	@echo "→ make vet"
	@$(GATE) vet
	@echo "→ make lint"
	@$(GATE) lint
	@echo "→ migrations-check"
	@bash scripts/tools/migrations-check.sh
	@echo "→ make test-int (юнит + integration, профиль покрытия)"
	@$(GATE) test-int
	@echo "→ make build"
	@$(GATE) build
	@echo "→ make gen-check"
	@$(GATE) gen-check
	@echo "→ make cover-check (профиль test-int)"
	@bash scripts/tools/cover.sh coverage.out $(COVER_FLOOR)
	@echo "✓ check clean"

##@ GEN
# mockery читает MOCKERY_CONFIG и MOCKERY_* из окружения поверх конфига, а конфиг ищет сам — .mockery.yaml
# раньше .mockery.yml: моки, выведенные мимо каталогов mocks/, gen-check не сверил бы. Конфиг — только
# --config .mockery.yml, окружение mockery не достаётся. GOPACKAGESDRIVER подменил бы пакеты, которые грузят
# mockery и golangci-lint (go/packages), — до шагов он тоже не доходит.
unexport $(filter MOCKERY_%,$(.VARIABLES)) GOPACKAGESDRIVER

# mockery грузит пакеты интерфейсов .mockery.yml и, пока код не собирается, моков не пишет: сборка — до него,
# с причиной. Пакеты mocks — вне сборки: мок, устаревший после правки интерфейса или типа, mockery и перепишет.
gen: ## Регенерация сгенерированного: sqlc, mockery, openapi.json (без запуска сервиса)
	@bash scripts/tools/versions.sh sqlc mockery
	sqlc generate
	@out=$$(go list -e -f '{{if .GoFiles}}{{.ImportPath}}{{end}}' ./... | grep -v '/mocks$$' | xargs -r go build 2>&1) || \
		{ echo "$$out" | head -30; \
		echo "FAIL: код не собирается (вывод выше) — моки mockery пишет по собранным пакетам: почини сборку, затем make gen"; exit 1; }
	mockery --config .mockery.yml
	go test ./cmd/api -run '^TestOpenAPISpec$$' -count=1 -args -update

# Моки сверяются с деревом до прогона mockery, а не с индексом: свежие моки после make gen, ещё не в
# индексе, — не дрейф, а ручная правка мока в дереве — дрейф, а не молча стёртая правка. Новый мок вне
# индекса — отдельный отказ: без git add он не уйдёт в коммит.
gen-check: ## Проверка, что sqlc, моки и openapi.json актуальны (шаг make check)
	@bash scripts/tools/versions.sh sqlc mockery
	@sqlc diff || { echo "FAIL: sqlc diff — вывод выше (дрейф сгенерированного чинит make gen)"; exit 1; }
	@out=$$(go test ./cmd/api -run '^TestOpenAPISpec$$' -count=1 2>&1) || \
		{ echo "$$out"; echo "FAIL: TestOpenAPISpec — вывод выше (расхождение с openapi.json чинит make gen)"; exit 1; }
	@before=$$(git ls-files -co --exclude-standard -- '**/mocks/*.go' | xargs -r cksum) && mockery --config .mockery.yml && \
	after=$$(git ls-files -co --exclude-standard -- '**/mocks/*.go' | xargs -r cksum) || \
		{ echo "FAIL: mockery или чтение моков — вывод выше"; exit 1; }; \
	if [ "$$before" != "$$after" ]; then \
		printf '%s\n%s\n' "$$before" "$$after" | sort | uniq -u | awk '{print "  " $$3}' | sort -u; \
		echo "FAIL: моки разошлись с кодом — mockery обновил их в дереве (файлы выше): обновлённые — в коммит, ручная правка мока не живёт"; exit 1; \
	fi
	@untracked=$$(git ls-files --others --exclude-standard -- '**/mocks/*.go'); \
	if [ -n "$$untracked" ]; then \
		echo "$$untracked" | sed 's/^/  /'; \
		echo "FAIL: новые моки не в индексе — git add (или интерфейса нет в .mockery.yml)"; exit 1; \
	fi
	@echo "OK: sqlc, моки и openapi.json совпадают с кодом"

##@ DB
migrate-up: ## Накатить миграции (требует PG_DSN; PG_MIGRATIONS_PATH default ./migrations)
	PG_MIGRATIONS_PATH=$${PG_MIGRATIONS_PATH:-./migrations} go run ./cmd/migrate up

migrate-down: ## Откатить последнюю миграцию (требует PG_DSN)
	PG_MIGRATIONS_PATH=$${PG_MIGRATIONS_PATH:-./migrations} go run ./cmd/migrate down

##@ E2E
e2e: ## Типизированный e2e-харнес (test/): up → pytest → down. Нужен Docker; ./.env.local опционален
	@bash scripts/tools/e2e.sh --format=detailed

e2e-smoke: ## Только smoke-набор (-m smoke) — шаг make release
	@bash scripts/tools/e2e.sh --smoke --format=detailed

##@ SCAFFOLD
new-domain: ## new-domain NAME=ordering [AGG=order] — скелет нового домена: срез Create и Get его агрегата
	@bash scripts/new-domain.sh "$(NAME)" "$(AGG)"

##@ INTEL
status: ## Сводка состояния репо для smartdev (A= "--full")
	@bash scripts/tools/status.sh $(A)

map: ## Список пакетов (A=./internal/...; символы пакета — go doc <pkg>)
	@go list $(if $(A),$(A),./...) 2>/dev/null | sed 's|^|  |'

search: ## Поиск по коду (Q=pattern [P=path]) — rg, fallback grep -rn
	@if command -v rg >/dev/null 2>&1; then \
		rg -n --max-count=80 -- "$(Q)" $(if $(P),$(P),.); \
	else \
		grep -rn --exclude-dir=.git -- "$(Q)" $(if $(P),$(P),.); \
	fi

##@ RELEASE
release: ## release VERSION=vX.Y.Z — confirm→preflight(+doctor)→check→e2e-smoke→govulncheck→tag→push lockstep→handoff→STOP (DRY_RUN=1 — только handoff)
	@bash scripts/release.sh "$(VERSION)"

##@ SETUP
# Хуки — первыми: установка инструментов идёт по сети, её сбой не оставляет клон без хуков.
setup: ## Подключить git-хуки scripts/git-hooks (core.hooksPath) и поставить pinned dev-tools
	@git config core.hooksPath scripts/git-hooks
	@echo "✓ git hooks: core.hooksPath=scripts/git-hooks"
	@bash scripts/install-tools.sh
	@echo "✓ setup: git hooks + dev-tools"

doctor: ## Fail-fast preflight: auth/env/drift
	@bash scripts/tools/doctor.sh $(A)

template-update: ## Обвязка шаблона в форк: новые теги шаблона; TO=template/vX.Y.Z — перенос (FROM= — база, PATHS='<пути>' — и код форка, PATHS=- — без него)
	@bash scripts/tools/template-update.sh "$(TO)" "$(FROM)" "$(PATHS)"

##@ META
plan-check: ## Формат планов .claude/plans/ (A=--summary — сводка активных планов)
	@bash scripts/tools/validate-plan.sh $(A)

validate-stack-docs: ## Валидатор stack-артефактов docs/stack (A=--stable — все 8 stable: вход de-template)
	@bash scripts/tools/validate-stack-doc.sh $(A) docs/stack

##@ DEV
local-deps-up: ## Поднять локальные зависимости для go run: postgres и зависимости китов графа (NATS, Redis, MinIO)
	@bash scripts/local-deps.sh up

local-deps-down: ## Снести локальные зависимости
	@bash scripts/local-deps.sh down

##@ EXTRA
test-fuzz: ## Короткие fuzz-прогоны (10s на цель; go test -fuzz работает per-пакет)
	@pkgs=$$(grep -rl 'func Fuzz' --include='*_test.go' internal/ | xargs -r -n1 dirname | sort -u); \
	[ -z "$$pkgs" ] && { echo "OK: fuzz-целей нет"; exit 0; }; \
	for p in $$pkgs; do \
		echo "→ fuzz ./$$p"; \
		go test -run='^$$' -fuzz=. -fuzztime=10s "./$$p" || exit 1; \
	done

test-bench: ## Бенчмарки
	go test -run=^$$ -bench=. -benchmem ./internal/domain/...

# Силу тестов держат мутации, а не процент покрытия: правки «было → стало» scripts/tools/mutants.txt по
# одной на исполнителя в его worktree .cache/mutate/wt, wt-2, … по снимку рабочего дерева (исполнителей — по ядрам слота и
# памяти, MUTATE_JOBS=N — явно), итог — выжившие списком; убитая с тем же блоком и файлами не гоняется заново
# (scripts/tools/mutate.py, rule tests-pipeline).
mutate: ## Мутационный прогон по рабочему дереву вне гейта, нужен Docker (A="<id> …" — эти заново, A=--anchors — только якоря, A=--build — только сборка мутаций, A=--check — якоря и сборка, A=--strict — шаг релиза: мутации снимка заново, устаревший якорь тоже код 1, A=--fresh — все заново)
	@python3 -I scripts/tools/mutate.py $(A)

# Покрытие — профиль одного прогона юнит + integration (make test-int) без сгенерированного и internal/testkit:
# доля statement'ов internal/ и pkg/ ≥ порога и ни одной функции internal/, pkg/ и cmd/ (кроме main) без
# исполненного statement'а (scripts/tools/cover.sh); make check проверяет профиль своего test-int, не гоняя тесты
# второй раз. Порог — факт, 100: запас ниже факта пропустил бы удалённые юнит-тесты usecase — их код
# попутно исполняют integration-тесты; блок, который тесты не исполнят по построению, — в списке
# непокрываемого cover.sh. Порог — константа гейта: ни окружение, ни командная строка его не меняют.
override COVER_FLOOR := 100
cover-check: ## Покрытие юнит + integration 100% (непокрываемое — список cover.sh), функций без тестов нет: make test-int и его профиль (FORMAT=detailed — все блоки)
	@$(GATE) test-int
	@bash scripts/tools/cover.sh $(DETAIL) coverage.out $(COVER_FLOOR)

tidy: ## go mod tidy
	go mod tidy
