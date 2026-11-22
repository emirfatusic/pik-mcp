FROM golang:1.26-alpine AS builder

WORKDIR /src

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN set -eux; \
    export CGO_ENABLED=0; \
    if [ -n "${TARGETOS:-}" ]; then export GOOS="${TARGETOS}"; fi; \
    if [ -n "${TARGETARCH:-}" ]; then export GOARCH="${TARGETARCH}"; fi; \
    case "${TARGETARCH:-}:${TARGETVARIANT:-}" in \
      arm:v7) export GOARM=7 ;; \
      arm:v6) export GOARM=6 ;; \
    esac; \
    PKG="github.com/mustafaGlobal/pik-mcp/internal/version"; \
    LDFLAGS="-s -w -X ${PKG}.Version=${VERSION} -X ${PKG}.Commit=${COMMIT} -X ${PKG}.Date=${DATE}"; \
    go build -trimpath -ldflags="${LDFLAGS}" -o /out/pik ./cmd/pik

FROM debian:bookworm-slim

ARG TARGETARCH
ARG TARGETVARIANT
ARG INSTALL_CLOUDFLARED=true

RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates tzdata netcat-openbsd curl; \
    if [ "${INSTALL_CLOUDFLARED}" = "true" ]; then \
      ARCH="${TARGETARCH:-$(dpkg --print-architecture)}"; \
      case "${ARCH}:${TARGETVARIANT:-}" in \
        amd64:*) CF_ARCH="amd64" ;; \
        arm64:*) CF_ARCH="arm64" ;; \
        arm:v6)  CF_ARCH="arm" ;; \
        arm:*)   CF_ARCH="armhf" ;; \
        armhf:*) CF_ARCH="armhf" ;; \
        armel:*) CF_ARCH="arm" ;; \
        *) echo "Unsupported architecture for cloudflared: ${ARCH}" >&2; exit 1 ;; \
      esac; \
      curl -fsSL "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${CF_ARCH}" \
        -o /usr/local/bin/cloudflared; \
      chmod 0755 /usr/local/bin/cloudflared; \
    fi; \
    apt-get purge -y --auto-remove curl; \
    rm -rf /var/lib/apt/lists/*

RUN groupadd -g 1000 olx && \
    useradd -u 1000 -g 1000 -m -s /bin/sh olx && \
    mkdir -p /data/config/olx-ba /data/cache/olx-ba && \
    chown -R 1000:1000 /data

COPY --from=builder /out/pik /usr/local/bin/pik

USER olx
WORKDIR /data

ENV HOME=/home/olx \
    XDG_CONFIG_HOME=/data/config \
    XDG_CACHE_HOME=/data/cache

VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/pik"]
CMD ["mcp", "--http", ":8080"]
