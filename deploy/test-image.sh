#!/usr/bin/env bash
# Builds the image and installs it on a throwaway PostgreSQL by running the commands of README.md
# with compose.yaml. Removes what it creates, and nothing else.
set -euo pipefail

deploy=$(cd "$(dirname "$0")" && pwd)
id=talent-test-$$-$RANDOM
pg=$id-pg
image=talent-test:$id
work=$(mktemp -d "${TMPDIR:-/tmp}/$id.XXXXXX")
export COMPOSE_PROJECT_NAME=$id

cleanup() {
  status=$?
  if [ -f "$work/.env" ]; then
    [ "$status" = 0 ] || (cd "$work" && docker compose logs --no-color app) >&2 || true
    (cd "$work" && docker compose down --remove-orphans >/dev/null 2>&1) || true
  fi
  docker rm -f -v "$pg" >/dev/null 2>&1 || true
  docker network rm "$id" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

# The sh block that follows "<!-- test: NAME -->" in the README, run as the reader would.
step() {
  local script
  script=$(awk -v mark="<!-- test: $1 -->" '$0 == mark {m=1; next} m && $0 == "```sh" {f=1; next} f && $0 == "```" {exit} f' "$deploy/README.md")
  [ -n "$script" ] || fail "no '$1' block in README.md"
  echo "== README: $1"
  (cd "$work" && bash -euo pipefail -c "$script")
}

docker build -t "$image" "$deploy/.."

cp -R "$deploy/compose.yaml" "$deploy/sql" "$work/"
sed -e "s|^TALENT_IMAGE=.*|TALENT_IMAGE=$image|" \
    -e "s|^SHARED_NETWORK=.*|SHARED_NETWORK=$id|" \
    -e "s|^POSTGRES_CONTAINER=.*|POSTGRES_CONTAINER=$pg|" \
    -e "s|^POSTGRES_SUPERUSER=.*|POSTGRES_SUPERUSER=admin|" \
    "$deploy/env.example" >"$work/.env"

docker network create "$id" >/dev/null
# Every statement is logged, so that a password reaching the server log is seen below.
docker run -d --name "$pg" --network "$id" -e POSTGRES_USER=admin -e POSTGRES_PASSWORD=throwaway \
  pgvector/pgvector:pg18 postgres -c log_statement=all -c log_min_duration_statement=0 \
  -c log_min_duration_sample=0 -c log_transaction_sample_rate=1 >/dev/null
for _ in $(seq 60); do
  docker exec "$pg" pg_isready -q -h 127.0.0.1 -U admin && break
  sleep 1
done
# An instance upgraded from before PostgreSQL 15: public does not belong to the database owner.
docker exec "$pg" psql -q -U admin -d postgres -c 'CREATE DATABASE talent'
docker exec "$pg" psql -q -U admin -d talent -c 'ALTER SCHEMA public OWNER TO admin'

step dump
step secrets
step roles
# Read now: the chown below takes the files away from an unprivileged runner.
passwords=$(cd "$work/secrets" && sed 's|.*//[^:]*:\([^@]*\)@.*|\1|' ./*_url && cat backup_password)
# The README's chown needs root; a container has it on any host.
docker run --rm -v "$work/secrets:/s" pgvector/pgvector:pg18 \
  sh -c 'chown 65532:65532 /s/*_url && chmod 400 /s/*_url'
step start

docker logs "$pg" >"$work/pg.log" 2>&1
grep -q 'CREATE DATABASE talent' "$work/pg.log" || fail "the server log is not being captured"
[ "$(wc -w <<<"$passwords")" -eq 4 ] || fail "expected 4 passwords"
for secret in $passwords; do
  ! grep -qF "$secret" "$work/pg.log" || fail "a password is in the server log"
done

app=$(cd "$work" && docker compose ps -q app)
[ "$(docker inspect -f '{{.State.Health.Status}}' "$app")" = healthy ] || fail "app is not healthy"
got=$(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.Memory}} {{.Config.User}}' "$app")
[ "$got" = "true 268435456 65532:65532" ] || fail "app runs with: $got"
docker top "$app" -eo uid,pid | awk 'NR > 1 && $1 != "65532" {bad=1} END {exit bad || NR < 2}' || fail "the process is not uid 65532"

# No port is published: ask for the interface from a neighbour on the shared network.
page=$(docker exec "$pg" bash -c 'exec 3<>/dev/tcp/app/8080; printf "GET / HTTP/1.0\r\nHost: app\r\n\r\n" >&3; cat <&3')
case $page in
*"200 OK"*'<div id='*) ;;
*) fail "the interface is not in the image: $page" ;;
esac

docker stats --no-stream --format 'app memory: {{.MemUsage}}' "$app"
docker image inspect -f '{{.Size}}' "$image" | awk '{printf "image size: %.1f MB\n", $1 / 1e6}'
echo OK
