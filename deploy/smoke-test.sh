#!/usr/bin/env bash
# Container smoke test (plan §7, Phase 1): start the image, check /healthz, /readyz
# and the protected /metrics, check the HEALTHCHECK, then stop it and expect a clean,
# drained shutdown. Also checks that the image refuses to start without a metrics
# token, and that the token never appears in the logs.
#
# Usage: deploy/smoke-test.sh IMAGE [EXPECTED_VERSION]
#   docker build -f deploy/Dockerfile --build-arg VERSION=smoke -t mile:smoke .
#   deploy/smoke-test.sh mile:smoke smoke
set -euo pipefail

# Git Bash on Windows rewrites arguments that look like paths, which breaks the
# volume mount below; this has no effect on Linux.
export MSYS_NO_PATHCONV=1

image="${1:?usage: deploy/smoke-test.sh IMAGE [EXPECTED_VERSION]}"
expected_version="${2:-}"
name="mile-smoke-$$"
secrets="$(mktemp -d)"
token="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"

cleanup() {
  docker rm -f "$name" "$name-notoken" >/dev/null 2>&1 || true
  rm -f "$secrets/metrics_token"
  rmdir "$secrets" 2>/dev/null || true
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  if docker inspect "$name" >/dev/null 2>&1; then
    echo "--- container log ---" >&2
    docker logs "$name" >&2 || true
  fi
  exit 1
}

status() { # status PATH [CURL_ARGS...] prints the HTTP status code
  local path="$1"
  shift
  curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@" "http://127.0.0.1:$port$path" || true
}

echo "== version"
out="$(docker run --rm "$image" version)"
echo "$out"
if [ -n "$expected_version" ]; then
  case "$out" in
    "mile $expected_version ("*) ;;
    *) fail "version printed '$out', expected version $expected_version" ;;
  esac
fi

echo "== without a metrics token the image refuses to start and says how to fix it"
docker run -d --name "$name-notoken" "$image" >/dev/null
for _ in $(seq 15); do
  [ "$(docker inspect -f '{{.State.Running}}' "$name-notoken")" = false ] && break
  sleep 1
done
[ "$(docker inspect -f '{{.State.Running}}' "$name-notoken")" = false ] ||
  fail "the container started without a metrics token"
[ "$(docker inspect -f '{{.State.ExitCode}}' "$name-notoken")" != 0 ] ||
  fail "the container exited with code 0 without a metrics token"
log="$(docker logs "$name-notoken" 2>&1)"
for want in MILE_METRICS_TOKEN_FILE "openssl rand -hex 32"; do
  case "$log" in
    *"$want"*) ;;
    *) fail "the start-up error does not mention '$want': $log" ;;
  esac
done
echo "refused, with a clear error"

echo "== start with a token file"
printf '%s' "$token" >"$secrets/metrics_token"
chmod 0644 "$secrets/metrics_token" # readable by the image's user, 10001
token_file="$secrets/metrics_token"
if command -v cygpath >/dev/null 2>&1; then
  token_file="$(cygpath -m "$token_file")" # Git Bash: a path Docker Desktop understands
fi
docker run -d --name "$name" \
  -p 127.0.0.1::8000 \
  --health-interval=2s --health-start-period=2s \
  -e MILE_METRICS_TOKEN_FILE=/run/secrets/metrics_token \
  -v "$token_file:/run/secrets/metrics_token:ro" \
  "$image" >/dev/null
port="$(docker port "$name" 8000/tcp | head -n 1 | sed 's/.*://')"
[ -n "$port" ] || fail "no published port"

for _ in $(seq 30); do
  [ "$(status /readyz)" = 200 ] && break
  sleep 1
done
[ "$(status /readyz)" = 200 ] || fail "/readyz did not answer 200 within 30 s"

echo "== endpoints"
[ "$(status /healthz)" = 200 ] || fail "/healthz is not 200"
[ "$(status /readyz)" = 200 ] || fail "/readyz is not 200"
[ "$(status /metrics)" = 401 ] || fail "/metrics without the token is not 401"
[ "$(status /metrics -H "Authorization: Bearer wrong-token-of-sufficient-length-000000")" = 401 ] ||
  fail "/metrics with a wrong token is not 401"
[ "$(status /metrics -H "Authorization: Bearer $token")" = 200 ] || fail "/metrics with the token is not 200"
metrics="$(curl -s --max-time 5 -H "Authorization: Bearer $token" "http://127.0.0.1:$port/metrics")"
grep -q '^mile_build_info{' <<<"$metrics" || fail "/metrics has no mile_build_info series"
echo "healthz 200, readyz 200, metrics 401 without and 200 with the token"

echo "== container health check"
for _ in $(seq 20); do
  [ "$(docker inspect -f '{{.State.Health.Status}}' "$name")" = healthy ] && break
  sleep 1
done
health="$(docker inspect -f '{{.State.Health.Status}}' "$name")"
[ "$health" = healthy ] || fail "the HEALTHCHECK reports '$health'"
echo "healthy"

echo "== graceful stop"
docker stop -t 15 "$name" >/dev/null
code="$(docker inspect -f '{{.State.ExitCode}}' "$name")"
[ "$code" = 0 ] || fail "exit code $code after SIGTERM, expected 0"
logs="$(docker logs "$name" 2>&1)"
case "$logs" in
  *'"msg":"HTTP shutdown complete"'*) ;;
  *) fail "the log has no 'HTTP shutdown complete'" ;;
esac
echo "stopped cleanly, exit code 0"

echo "== the token is absent from the logs"
case "$logs" in
  *"$token"*) fail "the metrics token appears in the container log" ;;
esac
echo "absent"

echo "OK: container smoke test passed for $image"
