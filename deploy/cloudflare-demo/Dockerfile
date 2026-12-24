# The demo Hub for App Review: the released Hub, the devmail test mail server (fake mailboxes,
# made-up people) and a start script that sets both up on every start. Built by wrangler with
# the repository as the context (wrangler.toml, image_build_context; Dockerfile.dockerignore
# lets only the Hub's Go sources and the start script in).
ARG HUB_VERSION=0.11.1

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS devmail
ARG TARGETARCH
WORKDIR /src
COPY hub/go.mod hub/go.sum ./
RUN go mod download
COPY hub/ .
RUN CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/devmail ./cmd/devmail

FROM ghcr.io/theoriuhd/postern-hub:${HUB_VERSION} AS hub

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata curl jq \
 && addgroup -S -g 10001 postern \
 && adduser -S -D -H -u 10001 -G postern -h /data -s /sbin/nologin postern \
 && mkdir -p /data /key && chown postern:postern /data /key && chmod 0700 /data /key
COPY --from=hub /usr/local/bin/postern-hub /usr/local/bin/postern-hub
COPY --from=devmail /out/devmail /usr/local/bin/devmail
COPY --chmod=0755 deploy/cloudflare-demo/demo-start.sh /usr/local/bin/demo-start
USER 10001:10001
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/demo-start"]
