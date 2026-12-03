#!/usr/bin/env bash
# test/stack/fork.sh <путь> — stdin в файл учебного форка в томе стека, как агент пишет файлы карты мимо кабинета:
# пишет сервис копии форка (busybox образа Postgres) и отдаёт файл владельцу api.

set -euo pipefail

E2E_ALL_PROFILES=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

docker compose -p "$E2E_PROJECT" "${COMPOSE_FILES[@]}" run --rm -T --no-deps --entrypoint sh projects \
    -c 'cat > "/projects/strategy/$1" && chown 65532:65532 "/projects/strategy/$1"' sh "$1"
