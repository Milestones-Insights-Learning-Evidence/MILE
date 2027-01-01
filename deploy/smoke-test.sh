#!/usr/bin/env bash
# Container smoke test (plan §7, Phases 1 and 2). Runs the image the way an operator would:
#
#   1. `version` prints the expected version.
#   2. On a private Docker network, start PostgreSQL with a TLS certificate from a throwaway
#      authority and run db/roles.sql in it with random role passwords, as the admin of a fresh
#      server would. Every command below runs with MILE_ENV=production and sslmode=verify-full.
#   3. `migrate` (as mile_migrator, its URL mounted as a _FILE secret) logs "schema up to date"
#      and applies every migration; a second run applies none.
#   4. `serve` refuses to start without a metrics token, as mile_migrator, with sslmode=require,
#      and when the server's certificate carries another name.
#   5. `serve` as mile_app: /healthz, /readyz (scope "database"), the protected /metrics with
#      its database pool series, and the HEALTHCHECK. While PostgreSQL is paused /readyz turns
#      503, and after it resumes 200 again.
#   6. The first account: refused with a wrong secret and from another site, done once with the
#      right one, and refused after that. Then that person signs in, creates the organisation and
#      a cohort, invites an intern and signs out, and the session has the client's address as a
#      trusted proxy reported it. The intern joins with the link, once, signs in
#      and changes their password.
#   7. SIGTERM gives a clean, drained shutdown.
#   8. No role password, metrics token, setup secret, invitation or person's password appears in any
#      container's log.
#
# Usage: deploy/smoke-test.sh IMAGE [EXPECTED_VERSION]
#   docker build -f deploy/Dockerfile --build-arg VERSION=smoke -t mile:smoke .
#   deploy/smoke-test.sh mile:smoke smoke
#
# Needs Docker, curl, openssl and a checkout of this repository (it reads db/roles.sql and the default
# PostgreSQL image from deploy/docker-compose.yml). Set MILE_POSTGRES_IMAGE to test against
# another PostgreSQL image. Everything it creates is named mile-smoke-<pid> and removed on exit.
set -euo pipefail

# Git Bash on Windows rewrites arguments that look like paths, which breaks the
# volume mounts below; this has no effect on Linux.
export MSYS_NO_PATHCONV=1

image="${1:?usage: deploy/smoke-test.sh IMAGE [EXPECTED_VERSION]}"
expected_version="${2:-}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
name="mile-smoke-$$"
db="$name-db"
net="$name-net"
secrets="$(mktemp -d)"

rand_hex() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }
token="$(rand_hex 32)"
setup_secret="$(rand_hex 32)"
person_password="$(rand_hex 16)"
intern_password="$(rand_hex 16)"
intern_new_password="$(rand_hex 16)"
admin_password="$(rand_hex 16)"
migrator_password="$(rand_hex 16)"
app_password="$(rand_hex 16)"
retention_password="$(rand_hex 16)"
backup_password="$(rand_hex 16)"

# Every container this script starts, so that cleanup and the final log check cover them all.
containers=("$db" "$name-migrate" "$name-migrate-again" "$name-notoken" "$name-migrator-role" "$name-unverified" "$name-wrong-name" "$name")

cleanup() {
  docker unpause "$db" >/dev/null 2>&1 || true
  docker rm -f -v "${containers[@]}" >/dev/null 2>&1 || true # -v: the database's anonymous volume
  docker network rm "$net" >/dev/null 2>&1 || true
  rm -f "$secrets"/{metrics_token,setup_secret,app_url,migrator_url,unverified_url,wrong_name_url} "$secrets"/{ca,server}.{key,crt} "$secrets/server.csr" "$secrets/server.ext"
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

wait_status() { # wait_status PATH CODE SECONDS: polls until PATH answers CODE; fails after SECONDS
  local path="$1" want="$2" deadline=$((SECONDS + $3)) got=""
  while [ "$SECONDS" -lt "$deadline" ]; do
    got="$(status "$path")"
    [ "$got" = "$want" ] && return 0
    sleep 1
  done
  fail "$path did not answer $want within $3 s (last: $got)"
}

secret_file() { # secret_file NAME VALUE: writes a secret file and prints a path Docker can mount
  local file="$secrets/$1"
  printf '%s' "$2" >"$file"
  chmod 0644 "$file" # readable by the image's user, 10001
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -m "$file" # Git Bash: a path Docker Desktop understands
  else
    printf '%s' "$file"
  fi
}

expect_refusal() { # expect_refusal CONTAINER WANTED_TEXT...: the detached container must exit non-zero, saying each text
  local c="$1" log
  shift
  for _ in $(seq 30); do
    [ "$(docker inspect -f '{{.State.Running}}' "$c")" = false ] && break
    sleep 1
  done
  [ "$(docker inspect -f '{{.State.Running}}' "$c")" = false ] || fail "$c is still running; it should have refused to start"
  [ "$(docker inspect -f '{{.State.ExitCode}}' "$c")" != 0 ] || fail "$c exited with code 0; it should have refused to start"
  log="$(docker logs "$c" 2>&1)"
  for want in "$@"; do
    case "$log" in
      *"$want"*) ;;
      *) fail "the start-up error of $c does not mention '$want': $log" ;;
    esac
  done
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

echo "== PostgreSQL with the MILE roles"
pg_image="${MILE_POSTGRES_IMAGE:-}"
if [ -z "$pg_image" ]; then
  # The default in `image: ${MILE_POSTGRES_IMAGE:-...}`; the ${ is literal text in that file.
  # shellcheck disable=SC2016
  pg_image="$(sed -n 's/^[[:space:]]*image:[[:space:]]*\${MILE_POSTGRES_IMAGE:-\([^}]*\)}[[:space:]]*$/\1/p' "$root/deploy/docker-compose.yml")"
fi
[ -n "$pg_image" ] || fail "no PostgreSQL image: set MILE_POSTGRES_IMAGE, or keep the default in deploy/docker-compose.yml"
echo "$pg_image"
docker network create "$net" >/dev/null
docker run -d --name "$db" --network "$net" -e POSTGRES_PASSWORD="$admin_password" "$pg_image" >/dev/null
# TCP, not the socket: during its first-start initialisation the server listens on its socket only.
for _ in $(seq 60); do
  docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres && break
  sleep 1
done
docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres || fail "PostgreSQL did not become ready within 60 s"
docker exec -i "$db" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
  -v migrator_password="$migrator_password" -v app_password="$app_password" \
  -v retention_password="$retention_password" -v backup_password="$backup_password" \
  -f - <"$root/db/roles.sql" || fail "db/roles.sql failed"
echo "roles and the empty mile database created, with random passwords"

echo "== TLS: a certificate for the database, issued by a throwaway authority"
(
  cd "$secrets" # relative names, which every openssl understands
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
    -subj "/CN=MILE smoke test CA" -keyout ca.key -out ca.crt
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -subj "/CN=$db" -keyout server.key -out server.csr
  printf 'subjectAltName=DNS:%s\n' "$db" >server.ext
  openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -set_serial 1 -days 1 -extfile server.ext -out server.crt
) >/dev/null 2>&1 || fail "openssl could not create the certificates"
docker exec -i -u postgres "$db" sh -c 'umask 077; cat >"$PGDATA/server.key"' <"$secrets/server.key"
docker exec -i -u postgres "$db" sh -c 'cat >"$PGDATA/server.crt"' <"$secrets/server.crt"
docker exec "$db" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
  -c "ALTER SYSTEM SET ssl = on" -c "SELECT pg_reload_conf()" >/dev/null || fail "PostgreSQL did not accept ssl = on"
# A second name for the same server, which its certificate does not carry.
docker network disconnect "$net" "$db"
docker network connect --alias "$db" --alias "$name-other" "$net" "$db"
echo "PostgreSQL serves TLS as $db"

verified="sslmode=verify-full&sslrootcert=/run/secrets/ca.crt"
app_url_file="$(secret_file app_url "postgres://mile_app:$app_password@$db:5432/mile?$verified")"
migrator_url_file="$(secret_file migrator_url "postgres://mile_migrator:$migrator_password@$db:5432/mile?$verified")"
unverified_url_file="$(secret_file unverified_url "postgres://mile_app:$app_password@$db:5432/mile?sslmode=require")"
wrong_name_url_file="$(secret_file wrong_name_url "postgres://mile_app:$app_password@$name-other:5432/mile?$verified")"
token_file="$(secret_file metrics_token "$token")"
setup_secret_file="$(secret_file setup_secret "$setup_secret")"
ca_file="$(secret_file ca.crt "$(cat "$secrets/ca.crt")")"
production=(-e MILE_ENV=production -e MILE_APP_DOMAIN=mile.example.org -v "$ca_file:/run/secrets/ca.crt:ro")

echo "== migrate, then migrate again"
migrations="$(find "$root/internal/database/migrations" -name '*.up.sql' | wc -l | tr -d ' ')"
migrate() { # migrate CONTAINER: runs `migrate` as mile_migrator and prints its log
  docker run --name "$1" --network "$net" "${production[@]}" \
    -e MILE_DATABASE_MIGRATOR_URL_FILE=/run/secrets/migrator_url \
    -v "$migrator_url_file:/run/secrets/migrator_url:ro" \
    "$image" migrate 2>&1
}
out="$(migrate "$name-migrate")" || fail "migrate failed: $out"
echo "$out"
for want in '"msg":"schema up to date"' "\"version\":$migrations" "\"applied\":$migrations"; do
  case "$out" in
    *"$want"*) ;;
    *) fail "the first migrate did not log $want" ;;
  esac
done
out="$(migrate "$name-migrate-again")" || fail "the second migrate failed: $out"
echo "$out"
for want in '"msg":"schema up to date"' "\"version\":$migrations" '"applied":0'; do
  case "$out" in
    *"$want"*) ;;
    *) fail "the second migrate did not log $want" ;;
  esac
done
echo "applied $migrations migrations, then none"

echo "== without a metrics token the image refuses to start and says how to fix it"
docker run -d --name "$name-notoken" --network "$net" "${production[@]}" \
  -e MILE_DATABASE_URL_FILE=/run/secrets/app_url \
  -v "$app_url_file:/run/secrets/app_url:ro" \
  "$image" >/dev/null
expect_refusal "$name-notoken" MILE_METRICS_TOKEN_FILE "openssl rand -hex 32"
echo "refused, with a clear error"

serve() { # serve CONTAINER URL_FILE [DOCKER_ARGS...]: starts `serve` with the metrics token
  local c="$1" url_file="$2"
  shift 2
  docker run -d --name "$c" --network "$net" "${production[@]}" "$@" \
    -e MILE_DATABASE_URL_FILE=/run/secrets/app_url \
    -e MILE_METRICS_TOKEN_FILE=/run/secrets/metrics_token \
    -v "$url_file:/run/secrets/app_url:ro" \
    -v "$token_file:/run/secrets/metrics_token:ro" \
    "$image" >/dev/null
}

echo "== in production, serve refuses a database server it cannot verify"
serve "$name-unverified" "$unverified_url_file"
expect_refusal "$name-unverified" "sslmode=verify-full" MILE_DATABASE_ALLOW_INSECURE=true
serve "$name-wrong-name" "$wrong_name_url_file"
expect_refusal "$name-wrong-name" "certificate is valid for $db, not $name-other"
echo "refused sslmode=require, and a certificate for another name"

echo "== as the migrator role, serve refuses to start"
serve "$name-migrator-role" "$migrator_url_file"
# The log is JSON, so the quotes around the role name are escaped in it.
expect_refusal "$name-migrator-role" 'connects as \"mile_migrator\"'
echo "refused, naming the role"

echo "== serve as the application role"
serve "$name" "$app_url_file" -p 127.0.0.1::8000 --health-interval=2s --health-start-period=2s \
  -e MILE_SETUP_SECRET_FILE=/run/secrets/setup_secret -v "$setup_secret_file:/run/secrets/setup_secret:ro" \
  -e MILE_TRUSTED_PROXIES=10.0.0.0/8,172.16.0.0/12,192.168.0.0/16 # this script plays the proxy, from the Docker host
port="$(docker port "$name" 8000/tcp | head -n 1 | sed 's/.*://')"
[ -n "$port" ] || fail "no published port"
wait_status /readyz 200 30

echo "== endpoints"
[ "$(status /healthz)" = 200 ] || fail "/healthz is not 200"
[ "$(status /readyz)" = 200 ] || fail "/readyz is not 200"
ready="$(curl -s --max-time 5 "http://127.0.0.1:$port/readyz")"
case "$ready" in
  *'"scope":"database"'*) ;;
  *) fail "/readyz does not report scope database: $ready" ;;
esac
[ "$(status /metrics)" = 401 ] || fail "/metrics without the token is not 401"
[ "$(status /metrics -H "Authorization: Bearer wrong-token-of-sufficient-length-000000")" = 401 ] ||
  fail "/metrics with a wrong token is not 401"
[ "$(status /metrics -H "Authorization: Bearer $token")" = 200 ] || fail "/metrics with the token is not 200"
metrics="$(curl -s --max-time 5 -H "Authorization: Bearer $token" "http://127.0.0.1:$port/metrics")"
grep -q '^mile_build_info{' <<<"$metrics" || fail "/metrics has no mile_build_info series"
grep -q '^mile_db_pool_' <<<"$metrics" || fail "/metrics has no mile_db_pool_* series"
echo "healthz 200, readyz 200 (database), metrics 401 without and 200 with the token"

echo "== the connections really are encrypted"
tls="$(docker exec "$db" psql -X -tA -U postgres -d postgres -c \
  "SELECT count(*) FILTER (WHERE s.ssl) || ' of ' || count(*) FROM pg_stat_ssl s JOIN pg_stat_activity a USING (pid) WHERE a.usename = 'mile_app'")"
[[ "$tls" =~ ^([1-9][0-9]*)\ of\ ([0-9]+)$ && "${BASH_REMATCH[1]}" = "${BASH_REMATCH[2]}" ]] ||
  fail "connections of mile_app using TLS: $tls"
echo "$tls connections of mile_app use TLS"

echo "== the first account is created once, and only with the secret"
setup_state() { curl -s --max-time 5 "http://127.0.0.1:$port/api/v1/setup"; }
setup() { # setup SECRET [CURL_ARGS...]: submits the setup form and prints the HTTP status code
  local secret="$1"
  shift
  # On standard input, so that no secret is in the arguments of a process.
  printf '{"setup_secret":"%s","name":"Smoke Test","email":"smoke@mile.example.org","password":"%s"}' \
    "$secret" "$person_password" | status /api/v1/setup -H "Content-Type: application/json" "$@" --data-binary @-
}
[ "$(setup_state)" = '{"needed":true,"secret_configured":true}' ] || fail "before setup: $(setup_state)"
code="$(setup "$(rand_hex 32)")"
[ "$code" = 403 ] || fail "setup with a wrong secret answered $code, expected 403"
code="$(setup "$setup_secret" -H "Origin: https://other.example.org")"
[ "$code" = 403 ] || fail "setup from another site answered $code, expected 403"
[ "$(setup_state)" = '{"needed":true,"secret_configured":true}' ] || fail "a refused setup changed the state: $(setup_state)"
code="$(setup "$setup_secret")"
[ "$code" = 204 ] || fail "setup answered $code, expected 204"
[ "$(setup_state)" = '{"needed":false}' ] || fail "after setup: $(setup_state)"
code="$(setup "$setup_secret")"
[ "$code" = 409 ] || fail "a second setup answered $code, expected 409"
echo "wrong secret 403, another site 403, the right one 204, a second time 409"

echo "== the first person signs in, creates the organisation and signs out"
session_url="http://127.0.0.1:$port/api/v1/session"
code="$(printf '{"email":"smoke@mile.example.org","password":"wrong-password"}' |
  status /api/v1/session -H "Content-Type: application/json" --data-binary @-)"
[ "$code" = 401 ] || fail "sign-in with a wrong password answered $code, expected 401"
answer="$(printf '{"email":"smoke@mile.example.org","password":"%s"}' "$person_password" |
  curl -s -i --max-time 15 -H "Content-Type: application/json" -H "X-Forwarded-For: 192.0.2.99, 203.0.113.7" --data-binary @- "$session_url" | tr -d '\r')"
cookie="$(sed -n 's/^Set-Cookie: \(__Host-mile_session=[^;]*\); Path=\/; Expires=[^;]*; HttpOnly; Secure; SameSite=Lax$/\1/p' <<<"$answer")"
[ -n "$cookie" ] || fail "sign-in gave no secure session cookie: $(head -n 1 <<<"$answer")"
session_token="${cookie#*=}"
session() { printf 'header = "Cookie: %s"\n' "$cookie" | curl -s --max-time 5 -K - "$session_url"; }
case "$(session)" in
  *'"role":"system_admin"'*'"needs_organisation":true'*) ;;
  *) fail "the first session: $(session)" ;;
esac
code="$(printf '{"organisation":"Smoke","department":"Backend","time_zone":"Africa/Cairo","working_days":[0,1,2,3,4]}' |
  status /api/v1/setup/organisation -H "Content-Type: application/json" -H "Cookie: $cookie" --data-binary @-)"
[ "$code" = 204 ] || fail "creating the organisation answered $code, expected 204"
case "$(session)" in
  *'"role":"hr_admin"'*'"needs_organisation":false'* | *'"role":"department_admin"'*'"needs_organisation":false'*) ;;
  *) fail "the session after creating the organisation: $(session)" ;;
esac
from="$(docker exec "$db" psql -X -tA -U postgres -d mile -c "SELECT host(ip) FROM sessions")"
[ "$from" = 203.0.113.7 ] || fail "the session has the address '$from', expected 203.0.113.7, which the proxy reported"
post() { # post PATH: sends standard input as the signed-in person and prints the answer
  curl -s --max-time 5 -H "Content-Type: application/json" -H "Cookie: $cookie" --data-binary @- "http://127.0.0.1:$port/api/v1$1"
}
department="$(session | sed -n 's/.*"department_id":"\([^"]*\)".*/\1/p')"
cohort="$(printf '{"name":"Smoke","department_id":"%s","starts_on":"%s","ends_on":"%s"}' "$department" "$(date -u +%Y)-01-01" "$(($(date -u +%Y) + 1))-12-31" |
  post /cohorts | sed -n 's/^{"id":"\(.*\)"}$/\1/p')"
[ -n "$cohort" ] || fail "creating a cohort gave no id"
invitation="$(printf '{"name":"Smoke Intern","email":"intern@mile.example.org","cohort_id":"%s"}' "$cohort" | post /invitations)"
invitation_token="$(sed -n 's|.*"link":"https://mile.example.org/join#\([^"]*\)".*|\1|p' <<<"$invitation")"
[ -n "$invitation_token" ] || fail "the invitation gave no link to https://mile.example.org/join"
code="$(status /api/v1/session -X DELETE -H "Cookie: $cookie")"
[ "$code" = 204 ] || fail "signing out answered $code, expected 204"
code="$(status /api/v1/session -H "Cookie: $cookie")"
[ "$code" = 401 ] || fail "the old cookie answered $code after signing out, expected 401"
echo "wrong password 401, signed in, organisation and cohort created, intern invited, signed out, the old cookie 401"

echo "== the intern joins with the link and signs in"
join() { printf '{"token":"%s","password":"%s"}' "$invitation_token" "$intern_password" | status /api/v1/join -H "Content-Type: application/json" --data-binary @-; }
code="$(join)"
[ "$code" = 204 ] || fail "joining answered $code, expected 204"
code="$(join)"
[ "$code" = 404 ] || fail "using the link again answered $code, expected 404"
intern_cookie="$(printf '{"email":"intern@mile.example.org","password":"%s"}' "$intern_password" |
  curl -s -i --max-time 15 -H "Content-Type: application/json" --data-binary @- "$session_url" | sed -n 's/^Set-Cookie: \([^;]*\);.*/\1/p')"
[ -n "$intern_cookie" ] || fail "the intern could not sign in"
code="$(printf '{"current_password":"%s","new_password":"%s"}' "$intern_password" "$intern_new_password" |
  status /api/v1/session/password -X PUT -H "Content-Type: application/json" -H "Cookie: $intern_cookie" --data-binary @-)"
[ "$code" = 204 ] || fail "changing the password answered $code, expected 204"
code="$(status /api/v1/session -H "Cookie: $intern_cookie")"
[ "$code" = 401 ] || fail "the session from before the change answered $code, expected 401"
echo "joined 204, the link a second time 404, signed in, password changed 204, the old session 401"

echo "== container health check"
for _ in $(seq 20); do
  [ "$(docker inspect -f '{{.State.Health.Status}}' "$name")" = healthy ] && break
  sleep 1
done
health="$(docker inspect -f '{{.State.Health.Status}}' "$name")"
[ "$health" = healthy ] || fail "the HEALTHCHECK reports '$health'"
echo "healthy"

echo "== readiness follows the database"
docker pause "$db" >/dev/null
wait_status /readyz 503 15
[ "$(status /healthz)" = 200 ] || fail "/healthz is not 200 while the database is paused"
docker unpause "$db" >/dev/null
wait_status /readyz 200 30
echo "503 while PostgreSQL was paused, 200 after it resumed; healthz stayed 200"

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

echo "== no secret appears in any container log"
all_logs=""
for c in "${containers[@]}"; do
  all_logs+="$(docker logs "$c" 2>&1 || true)"$'\n'
done
for secret in "$token" "$session_token" "$setup_secret" "$person_password" "$intern_password" "$intern_new_password" "$invitation_token" "$admin_password" "$migrator_password" "$app_password" "$retention_password" "$backup_password"; do
  case "$all_logs" in
    *"$secret"*) fail "a secret appears in a container log (check the logs of ${containers[*]})" ;;
  esac
done
echo "absent: the metrics token, the setup secret, the session token, the invitation, both people's passwords and all five database passwords"

echo "OK: container smoke test passed for $image"
