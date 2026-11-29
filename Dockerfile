# syntax=docker/dockerfile:1

ARG GO_VERSION=1.25
ARG PYTHON_VERSION=3.12
ARG DENO_VERSION=2.9.8

# -----------------------------------------------------------------------------
# deno binary (official multi-arch image, used only as a file source)
# -----------------------------------------------------------------------------
FROM denoland/deno:bin-${DENO_VERSION} AS deno

# -----------------------------------------------------------------------------
# Build stage: Pkl CLI, Go code generation (Pkl + ent), CGO build
# -----------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS build

ARG BUILDARCH
ARG TARGETARCH
ARG PKL_VERSION=0.31.1
ARG PKL_SHA256_AMD64=618f13955d755cafbfe8c9cba1d27635848cd49dbc6abffd398d2751db1231bf
ARG PKL_SHA256_ARM64=7ef10e743daa921fb94ae7bdb9ec6986f362bf250c55814b9ea2aeb13f2d083e

RUN set -eux; \
    case "${BUILDARCH}" in \
      amd64) pkl_arch=amd64;   pkl_sha="${PKL_SHA256_AMD64}" ;; \
      arm64) pkl_arch=aarch64; pkl_sha="${PKL_SHA256_ARM64}" ;; \
      *) echo "unsupported BUILDARCH: ${BUILDARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /usr/local/bin/pkl \
      "https://github.com/apple/pkl/releases/download/${PKL_VERSION}/pkl-linux-${pkl_arch}"; \
    echo "${pkl_sha}  /usr/local/bin/pkl" | sha256sum -c -; \
    chmod +x /usr/local/bin/pkl; \
    pkl --version

# Cross C toolchain, only when building for a different arch than the builder (CGO + sqlite3).
RUN set -eux; \
    if [ "${BUILDARCH}" != "${TARGETARCH}" ]; then \
      case "${TARGETARCH}" in \
        amd64) pkgs="gcc-x86-64-linux-gnu libc6-dev-amd64-cross" ;; \
        arm64) pkgs="gcc-aarch64-linux-gnu libc6-dev-arm64-cross" ;; \
      esac; \
      apt-get update; apt-get install -y --no-install-recommends ${pkgs}; \
      rm -rf /var/lib/apt/lists/*; \
    fi

WORKDIR /src

# go.sum is gitignored, so it is produced here. "download all" (not "mod tidy")
# also records the sums that `go tool pkl-gen-go` needs and never rewrites go.mod.
COPY go.mod ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download all

# Generate env/ from the Pkl template (this also fills the Pkl package cache).
COPY config/templates/ config/templates/
RUN --mount=type=cache,target=/go/pkg/mod \
    go tool pkl-gen-go config/templates/TgDownloaderConfig.pkl

# Generate ent/ from the schemas.
COPY ent/ ent/
RUN --mount=type=cache,target=/go/pkg/mod \
    go generate ./ent

COPY main.go ./
COPY src/ src/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eux; \
    case "${TARGETARCH}" in amd64) cc=x86_64-linux-gnu-gcc ;; arm64) cc=aarch64-linux-gnu-gcc ;; esac; \
    if [ "${BUILDARCH}" = "${TARGETARCH}" ]; then cc=gcc; fi; \
    CGO_ENABLED=1 GOOS=linux GOARCH="${TARGETARCH}" CC="${cc}" \
      go build -trimpath -ldflags="-s -w" -o /out/tg-downloader .

# -----------------------------------------------------------------------------
# Pkl CLI for the TARGET architecture (downloaded, never executed, in this stage)
# -----------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS pkl-target
ARG TARGETARCH
ARG PKL_VERSION=0.31.1
ARG PKL_SHA256_AMD64=618f13955d755cafbfe8c9cba1d27635848cd49dbc6abffd398d2751db1231bf
ARG PKL_SHA256_ARM64=7ef10e743daa921fb94ae7bdb9ec6986f362bf250c55814b9ea2aeb13f2d083e
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    case "${TARGETARCH}" in \
      amd64) pkl_arch=amd64;   pkl_sha="${PKL_SHA256_AMD64}" ;; \
      arm64) pkl_arch=aarch64; pkl_sha="${PKL_SHA256_ARM64}" ;; \
    esac; \
    curl -fsSL -o /pkl "https://github.com/apple/pkl/releases/download/${PKL_VERSION}/pkl-linux-${pkl_arch}"; \
    echo "${pkl_sha}  /pkl" | sha256sum -c -; \
    chmod +x /pkl

# -----------------------------------------------------------------------------
# Runtime stage
# -----------------------------------------------------------------------------
FROM python:${PYTHON_VERSION}-slim-bookworm AS runtime

ENV DEBIAN_FRONTEND=noninteractive \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates ffmpeg \
    && rm -rf /var/lib/apt/lists/*

# One venv holds yt-dlp (+ yt-dlp-ejs via the "default" extra), the bgutil plugin
# (pinned to the pot-server version) and gallery-dl, which imports yt-dlp.
ARG BGUTIL_VERSION=2.0.2
RUN python -m venv /opt/venv \
    && /opt/venv/bin/pip install "yt-dlp[default]" "bgutil-ytdlp-pot-provider==${BGUTIL_VERSION}" gallery-dl \
    && ln -s /opt/venv/bin/yt-dlp /usr/local/bin/yt-dlp \
    && ln -s /opt/venv/bin/gallery-dl /usr/local/bin/gallery-dl

COPY --from=deno /deno /usr/local/bin/deno
COPY --from=pkl-target /pkl /usr/local/bin/pkl
COPY docker/yt-dlp.conf /etc/yt-dlp.conf

RUN groupadd --gid 10001 app \
    && useradd --uid 10001 --gid 10001 --create-home --home-dir /home/app --shell /usr/sbin/nologin app \
    && mkdir -p /app/config /app/data \
    && chown app:app /app/data

COPY --from=build /out/tg-downloader /app/tg-downloader
COPY config/templates/ /app/config/templates/
# Pre-seed the Pkl package cache so the bot never needs network to read its config.
COPY --from=build --chown=app:app /root/.pkl/cache /home/app/.pkl/cache
COPY --chmod=0755 docker/entrypoint.sh /usr/local/bin/docker-entrypoint.sh

# yt-dlp writes its cache and reads an optional per-run user config from these
# locations, so the root filesystem can stay read-only (both are tmpfs in compose).
ENV XDG_CACHE_HOME=/tmp/cache \
    XDG_CONFIG_HOME=/tmp/config

USER app
WORKDIR /app/data
VOLUME ["/app/data"]

# PID 1 is the init process (compose "init: true"), so look for the app by process name.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["sh", "-c", "for f in /proc/[0-9]*/comm; do [ \"$(cat \"$f\" 2>/dev/null)\" = tg-downloader ] && exit 0; done; exit 1"]

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["/app/tg-downloader"]
