# syntax=docker/dockerfile:1.7
# Postern push relay, built from source.
#   docker build -f relay/Dockerfile -t postern-relay .     (context: repository root)
# Release images are built by GoReleaser from relay/Dockerfile.goreleaser instead.

ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.22

FROM golang:${GO_VERSION}-alpine AS build
ARG VERSION=dev
WORKDIR /src/relay
# Build the relay module on its own (no go.work), so hub/ is not needed.
ENV GOWORK=off CGO_ENABLED=0
COPY relay/go.mod relay/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY relay/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/postern-relay ./cmd/relay

FROM alpine:${ALPINE_VERSION}
RUN set -eu; \
    apk add --no-cache ca-certificates tzdata; \
    addgroup -S -g 10001 relay; \
    adduser -S -D -H -u 10001 -G relay -h /data -s /sbin/nologin relay; \
    mkdir -p /data; \
    chown relay:relay /data; \
    chmod 0700 /data
COPY --from=build /out/postern-relay /usr/local/bin/postern-relay
ENV RELAY_LISTEN=:8090 \
    RELAY_DATA_DIR=/data
USER 10001:10001
WORKDIR /data
VOLUME ["/data"]
EXPOSE 8090
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8090/healthz || exit 1
ENTRYPOINT ["postern-relay"]
CMD ["serve"]
