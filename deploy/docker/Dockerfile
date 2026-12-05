# syntax=docker/dockerfile:1.7
#
# Postern Hub — multi-stage image: web app (Node) → static Go binary → small runtime.
#
# Build from the REPOSITORY ROOT (the build context must contain hub/ and apps/):
#
#   docker build -f deploy/docker/Dockerfile -t postern-hub \
#     --build-arg VERSION=1.0.0 --build-arg COMMIT=$(git rev-parse HEAD) .
#
# Build-context filtering lives in deploy/docker/Dockerfile.dockerignore (BuildKit picks
# up "<Dockerfile>.dockerignore" next to the Dockerfile, so no root .dockerignore is needed).
#
# Runtime layout: data in /data, master key in /key (keep it on a separate volume and
# back it up separately), listens on :8080, runs as uid/gid 10001.

ARG NODE_VERSION=22
ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.22

# ── 1. Web app ──────────────────────────────────────────────────────────────
FROM node:${NODE_VERSION}-alpine AS web
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    PNPM_HOME=/pnpm \
    CI=true
RUN corepack enable
WORKDIR /src
# The whole (filtered) context: the web app depends on workspace packages.
COPY . .
# Tolerates a checkout without apps/web: then the Hub keeps its embedded placeholder.
RUN --mount=type=cache,id=postern-pnpm-store,target=/pnpm/store \
    set -eu; \
    mkdir -p /out/web; \
    if [ -f apps/web/package.json ]; then \
      pnpm config set store-dir /pnpm/store; \
      pnpm install --frozen-lockfile --filter "@postern/web..."; \
      pnpm --filter @postern/web build; \
      cp -R apps/web/dist/. /out/web/; \
    else \
      echo "apps/web not found: building the Hub with its placeholder web app"; \
    fi

# ── 2. Hub binary ───────────────────────────────────────────────────────────
FROM golang:${GO_VERSION}-alpine AS hub
ARG VERSION=0.0.0-docker
ARG COMMIT=
ARG DATE=
# Build the hub module on its own (hermetic: hub/go.mod + hub/go.sum only).
ENV CGO_ENABLED=0 \
    GOWORK=off \
    GOFLAGS=-trimpath
WORKDIR /src/hub
COPY hub/go.mod hub/go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY hub/ ./
COPY --from=web /out/web /tmp/webdist
RUN set -eu; \
    if [ -f /tmp/webdist/index.html ]; then \
      mkdir -p internal/webui/dist; \
      find internal/webui/dist -mindepth 1 -maxdepth 1 ! -name .keep -exec rm -rf {} +; \
      cp -R /tmp/webdist/. internal/webui/dist/; \
    fi
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    pkg=postern/hub/internal/version; \
    date="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"; \
    go build \
      -ldflags "-s -w -X ${pkg}.Version=${VERSION} -X ${pkg}.Commit=${COMMIT} -X ${pkg}.Date=${date}" \
      -o /out/postern-hub ./cmd/hub; \
    /out/postern-hub version

# ── 3. Runtime ──────────────────────────────────────────────────────────────
# Alpine (not distroless) so the HEALTHCHECK can use busybox wget.
FROM alpine:${ALPINE_VERSION}
ARG VERSION=0.0.0-docker
LABEL org.opencontainers.image.title="Postern Hub" \
      org.opencontainers.image.description="Self-hosted, cross-provider mail sync server" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/TheOriUHD/postern" \
      org.opencontainers.image.licenses="LicenseRef-PolyForm-Noncommercial-1.0.0-with-additional-permission"
RUN set -eu; \
    apk add --no-cache ca-certificates tzdata; \
    addgroup -S -g 10001 postern; \
    adduser -S -D -H -u 10001 -G postern -h /data -s /sbin/nologin postern; \
    mkdir -p /data /key; \
    chown postern:postern /data /key; \
    chmod 0700 /data /key
COPY --from=hub /out/postern-hub /usr/local/bin/postern-hub
# The pre-rename command name keeps working (`docker compose exec hub mailclient-hub doctor`).
RUN ln -s postern-hub /usr/local/bin/mailclient-hub
ENV POSTERN_DATA_DIR=/data \
    POSTERN_KEY_FILE=/key/hub.key \
    POSTERN_LISTEN=:8080
USER 10001:10001
WORKDIR /data
VOLUME ["/data", "/key"]
EXPOSE 8080
# With built-in TLS (POSTERN_TLS_DOMAIN) the Hub listens on :443/:80 instead — override or
# disable this healthcheck in that case.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/api/v1/info || exit 1
ENTRYPOINT ["postern-hub"]
CMD ["serve"]
