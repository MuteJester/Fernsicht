# fernsicht CLI — minimal container image.
#
# Two-stage build:
#   1. golang:1.26-alpine — produces a stripped, CGO-free binary.
#   2. alpine:3.20 — minimal runtime with /bin/sh + ca-certificates.
#
# We pick alpine over distroless/scratch because the wrap subcommand
# needs to spawn subprocesses; users typically `apk add python` etc.
# in derived images so their wrapped commands have an interpreter.
# distroless/static would require building everything we wrap into a
# bespoke image — defeats the "wrap any command" pitch.
#
# Image is built multi-arch (linux/amd64, linux/arm64) by the
# .github/workflows/cli-docker.yml workflow on every CLI release.
#
# Build context: the repository root (the CLI is the self-contained
# module under cli/).

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
ARG SOURCE_DATE_EPOCH

# Reproducibility: respecting SOURCE_DATE_EPOCH lets us match the
# binary checksum produced by `make dist` outside of Docker.
ENV CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH}

WORKDIR /src

COPY cli/ ./cli/

WORKDIR /src/cli

# --buildvcs=false avoids embedding git-state info that varies per
# build context. -trimpath strips local paths. -buildid= clears the
# random build ID. -s -w drops symbol table + debug.
RUN go build \
      -trimpath \
      -buildvcs=false \
      -ldflags="-s -w -buildid= \
                -X main.version=${VERSION} \
                -X main.commit=${COMMIT} \
                -X main.buildDate=${BUILD_DATE}" \
      -o /out/fernsicht \
      ./cmd/fernsicht


# ---------- runtime ----------

FROM alpine:3.20

# ca-certificates so `fernsicht update` and --webhook over HTTPS work
# out-of-the-box. tini for clean signal forwarding to
# wrapped subprocesses (Ctrl-C in `docker run` reaches the wrapped
# command's process group correctly).
#
# Also create a non-root user — fernsicht never needs root privileges
# for any of its operations (no raw sockets, no privileged mounts).
# Running unprivileged by default mitigates the `docker run --rm
# fernsicht ... -- <hostile-command>` escape-via-root class of attack
# if the wrapped command is untrusted. Users who need root in the
# wrapped process can pass `docker run --user 0` explicitly.
RUN apk add --no-cache ca-certificates tini && \
    adduser -D -H -u 10001 -s /sbin/nologin fernsicht && \
    mkdir -p /state && chown 10001:10001 /state

# Job records live under the state directory; the user has no home.
ENV FERNSICHT_STATE_DIR=/state
VOLUME /state

COPY --from=builder /out/fernsicht /usr/local/bin/fernsicht

USER fernsicht:fernsicht

# tini handles PID 1 responsibilities (signal forwarding, zombie
# reaping); fernsicht itself is the actual entrypoint.
ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/fernsicht"]

# OCI labels for the GitHub Container Registry.
LABEL org.opencontainers.image.title="fernsicht" \
      org.opencontainers.image.description="Run any command as a job you can check on later" \
      org.opencontainers.image.source="https://github.com/MuteJester/Fernsicht" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.documentation="https://github.com/MuteJester/Fernsicht/blob/main/cli/README.md"
