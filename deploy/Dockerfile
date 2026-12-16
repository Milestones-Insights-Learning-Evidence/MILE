# MILE (Milestones, Insight, Learning & Evidence) - multi-stage single-binary container build
# Reference: docs/adr/ADR-01-go-sqlc-single-binary.md, docs/IMPLEMENTATION_PLAN.md §7 (Phases 1 and 8)
#
# Build from the repository root (the build context is the whole module, not deploy/):
#   docker build -f deploy/Dockerfile --build-arg VERSION=0.1.0 -t mile:0.1.0 .
#
# Check a built image the way CI does: deploy/smoke-test.sh mile:0.1.0
#
# ---------------------------------------------------------------------------
# Listening address and the metrics token
# ---------------------------------------------------------------------------
# Inside a container, 127.0.0.1 is the container's own loopback: a published port
# never reaches it. The image therefore listens on every interface of the container
# (MILE_HTTP_ADDR=0.0.0.0:8000). Who can reach that port is decided outside, by the
# publish option: -p 127.0.0.1:8000:8000 for this machine only.
#
# A listener beyond loopback makes the metrics token mandatory, so the container
# refuses to start without one and says how to fix it. Mount the token as a file:
#
#   openssl rand -hex 32 > ./secrets/mile_metrics_token
#   docker run --rm -p 127.0.0.1:8000:8000 \
#     -e MILE_METRICS_TOKEN_FILE=/run/secrets/mile_metrics_token \
#     -v "$PWD/secrets/mile_metrics_token:/run/secrets/mile_metrics_token:ro" \
#     mile:0.1.0
#
# The file form keeps the token out of `docker inspect` and shell history. The file
# must be readable by user 10001, which the server runs as.
#
# ---------------------------------------------------------------------------
# Stopping
# ---------------------------------------------------------------------------
# On SIGTERM the server stops accepting work, reports 503 on /readyz, and drains
# requests for up to MILE_HTTP_SHUTDOWN_TIMEOUT_SEC (10 s by default). Docker kills a
# container 10 s after SIGTERM unless told otherwise, so give it longer than the
# drain: `docker stop -t 15`, or `stop_grace_period: 15s` in Compose.
#
# ---------------------------------------------------------------------------
# Base image pinning
# ---------------------------------------------------------------------------
# Both stages are pinned to an explicit patch tag AND an immutable multi-arch
# manifest digest, resolved on 2026-12-12. Floating tags (`golang:1.26-alpine`,
# `alpine:3.24`) must not be used here. Both stages use the same Alpine release.
# To bump, resolve the new digest first: `docker buildx imagetools inspect <image>:<tag>`.

FROM golang:1.26.12-alpine3.24@sha256:331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/mile ./cmd/mile

FROM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN adduser -D -u 10001 mile
USER mile
WORKDIR /app
COPY --from=builder /out/mile /usr/local/bin/mile

ENV MILE_HTTP_ADDR=0.0.0.0:8000
EXPOSE 8000

# Liveness only: /healthz stays 200 while the process drains, so orchestrators that
# need drain-aware routing must probe /readyz instead. BusyBox wget is used because
# the runtime image ships no curl. If you change the port in MILE_HTTP_ADDR, change
# EXPOSE, this check and your publish option with it.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --quiet --spider --tries=1 http://127.0.0.1:8000/healthz || exit 1

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/mile"]
CMD ["serve"]
