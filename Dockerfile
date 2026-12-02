ARG BUILDPLATFORM=linux/amd64
ARG TARGETPLATFORM=linux/amd64

# Базы закреплены digest'ом: тег переезжает молча, образ с тем же тегом — уже другой.
FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build
WORKDIR /src

ARG TARGET=api
ARG TARGETPLATFORM
ARG VERSION=dev
ARG GIT_SHA=unknown

# apk кеш переживает между билдами (≈60s → ≈1s).
RUN --mount=type=cache,target=/var/cache/apk,sharing=locked \
    apk add --update-cache git openssh-client ca-certificates

ENV GOPRIVATE=git.stit.tech/*

# go-mod cache (/go/pkg/mod) и go-build cache (/root/.cache/go-build) через
# --mount=type=cache: между билдами api/migrate, между коммитами
# без изменения go.mod — переиспользуются. Эффект: первый билд тот же,
# повторные ~5-15s вместо ~60-90s.
# Приватные модули GOPRIVATE git берёт по SSH ключом ssh-agent хоста (docker buildx build --ssh default):
# сокет агента виден только этому RUN, в слои образа ключ не попадает. Ключ хоста принимается при первом
# соединении (accept-new): чужой сервер под этим именем модуль не подменит — содержимое сверяет go.sum.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=ssh,required=true \
    GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=url.git@git.stit.tech:.insteadOf GIT_CONFIG_VALUE_0=https://git.stit.tech/ \
    GIT_SSH_COMMAND='ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new' \
    go mod download

COPY . ./

# seed-admin — вторым бинарём того же образа: установка заводит им учётную запись.
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    set -eux; \
    case "$TARGETPLATFORM" in \
      linux/amd64) GOARCH=amd64 ;; \
      linux/arm64) GOARCH=arm64 ;; \
      *) GOARCH=amd64 ;; \
    esac; \
    CGO_ENABLED=0 GOOS=linux GOARCH=$GOARCH \
    go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${GIT_SHA}" \
      -o /app ./cmd/${TARGET}; \
    CGO_ENABLED=0 GOOS=linux GOARCH=$GOARCH \
    go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${GIT_SHA}" \
      -o /seed-admin ./cmd/seed-admin

# Утилита слоя КПО (layer-tools/) идёт из контекста сборки, пакеты Python — по хэшам requirements.lock: колёса под
# платформу образа, самопроверка — на колёсах платформы сборки (без эмуляции). Байткод — заранее, unchecked-hash: в
# образе папки только на чтение, и без него каждый запуск утилиты компилировал бы её модули заново. Права — явно, не
# по umask машины сборки: читают все, пишет только root.
FROM --platform=$BUILDPLATFORM python:3.13-slim-trixie@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7 AS layer
ARG TARGETPLATFORM
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_ROOT_USER_ACTION=ignore
COPY layer-tools/requirements.lock /tmp/requirements.lock
RUN --mount=type=cache,target=/root/.cache/pip \
    set -eux; \
    case "$TARGETPLATFORM" in \
      linux/amd64) ARCH=x86_64 ;; \
      linux/arm64) ARCH=aarch64 ;; \
      *) echo "layer: колёс под $TARGETPLATFORM в requirements.lock нет" >&2; exit 1 ;; \
    esac; \
    pip install --require-hashes --only-binary=:all: -r /tmp/requirements.lock; \
    pip install --require-hashes --only-binary=:all: --target /opt/layer-deps \
      --implementation cp --python-version 3.13 --abi cp313 \
      --platform manylinux_2_28_$ARCH --platform manylinux_2_17_$ARCH --platform manylinux2014_$ARCH \
      -r /tmp/requirements.lock; \
    if [ -d /opt/layer-deps/bin ]; then mv /opt/layer-deps/bin /tmp/layer-deps-bin; fi
COPY layer-tools/manifest.json /opt/layer-tools/manifest.json
COPY layer-tools/xpm-deep-dive /opt/layer-tools/xpm-deep-dive
COPY layer-tools/method-context /opt/layer-tools/method-context
RUN python3 -I -B /opt/layer-tools/xpm-deep-dive/scripts/xpm.py selftest && \
    python3 -I -m compileall -q -f --invalidation-mode unchecked-hash /opt/layer-tools /opt/layer-deps && \
    chmod -R u=rwX,go=rX /opt/layer-tools /opt/layer-deps
# Опись встроенного проекта (builtin/) — только чтение; /app-data — папка данных приложения: пустой том берёт её
# владельца 65532 из образа.
COPY builtin /opt/builtin
RUN chmod -R u=rwX,go=rX /opt/builtin && mkdir -m 0750 /opt/app-data

# Без shell и пакетного менеджера, CA-сертификаты в базе, процесс — не root; Python 3.13 — для утилиты слоя.
FROM gcr.io/distroless/python3-debian13:nonroot@sha256:72de1dda9d4c52c370e2ef2d93c28e3e1a8193c92058b7dfa42bace38a83d114
COPY --from=build /app /app
COPY --from=build /seed-admin /seed-admin
COPY --from=layer /opt/layer-deps /usr/local/lib/python3.13/dist-packages
COPY --from=layer /opt/layer-tools /opt/layer-tools
COPY --from=layer /opt/builtin /opt/builtin
COPY --from=layer --chown=65532:65532 /opt/app-data /app-data
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/app"]
