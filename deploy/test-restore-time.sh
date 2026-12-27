#!/usr/bin/env bash
# Times a restore of 100 000 operations (test 21: back within 4 hours): fills a throwaway PostgreSQL,
# runs backup.sh, follows "Restaurer la base talent" of README.md, and compares the rows of every table
# and the balance of every account. Removes what it creates, and nothing else.
# Needs Docker, Go and restic on PATH.
set -euo pipefail

deploy=$(cd "$(dirname "$0")" && pwd)
. "$deploy/test-lib.sh"
command -v restic >/dev/null || fail "restic is not on PATH: install 0.17 or later (https://github.com/restic/restic/releases)"

id=talent-restore-time-$$-$RANDOM
pg=$id-pg
work=$(mktemp -d "${TMPDIR:-/tmp}/$id.XXXXXX")
export COMPOSE_PROJECT_NAME=$id
export RESTIC_CACHE_DIR=$work/cache

cleanup() {
  docker rm -f -v "$pg" >/dev/null 2>&1 || true
  docker network rm "$id" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

cp -R "$deploy/compose.yaml" "$deploy/sql" "$deploy/backup.sh" "$deploy/backup.env.example" "$work/"
sed -e "s|^SHARED_NETWORK=.*|SHARED_NETWORK=$id|" \
    -e "s|^POSTGRES_CONTAINER=.*|POSTGRES_CONTAINER=$pg|" \
    -e "s|^POSTGRES_SUPERUSER=.*|POSTGRES_SUPERUSER=admin|" \
    "$deploy/env.example" >"$work/.env"
systemctl() { :; } # there is no timer here

sql() { docker exec -i "$pg" psql -qtA -F' ' -v ON_ERROR_STOP=1 -U admin -d talent -c "$1"; }
counts() { docker exec -i "$pg" psql -qtA -F' ' -v ON_ERROR_STOP=1 -U admin -d talent <"$deploy/sql/counts.sql"; }
# The sum talent.balance_today makes, for every account of every family.
balances() {
  sql "SELECT p.account_id, p.opening_balance + coalesce(sum(o.amount), 0)
       FROM talent.account_private p LEFT JOIN talent.operation o
         ON o.space_id = p.space_id AND o.account_id = p.account_id AND o.state = 'posted'
       GROUP BY p.space_id, p.account_id, p.opening_balance ORDER BY 1"
}
times=()
timed() { # label, command
  local label=$1 start=$SECONDS
  shift
  "$@" || fail "$label"
  times+=("$(printf '%5d s  %s' $((SECONDS - start)) "$label")")
}

docker network create "$id" >/dev/null
docker run -d --name "$pg" --network "$id" -p 127.0.0.1::5432 -e POSTGRES_USER=admin -e POSTGRES_PASSWORD=throwaway \
  pgvector/pgvector:pg18 >/dev/null
for _ in $(seq 60); do
  docker exec "$pg" pg_isready -q -h 127.0.0.1 -U admin && break
  sleep 1
done
cd "$work"

step secrets || fail "secrets"
docker exec "$pg" psql -q -U admin -d postgres -c 'CREATE DATABASE talent'
step roles || fail "roles"
port=$(docker port "$pg" 5432/tcp | sed 's/.*://')
local_url() { sed "s|@$pg:5432/talent|@127.0.0.1:$port/talent?sslmode=disable|" "$work/secrets/$1_url"; }
# shortcut: the migration runs from the sources, so that the pull and start of the image are not timed;
# test-image.sh runs the image.
migrate() {
  (cd "$deploy/.." && TALENT_ORIGIN=http://localhost TALENT_MIGRATE_URL="$(local_url owner)" go run ./cmd/talent migrate)
}
migrate || fail "migrate"
(cd "$deploy/.." &&
  TALENT_SEED_URL="postgres://admin:throwaway@127.0.0.1:$port/talent?sslmode=disable" TALENT_SEED_APP_URL="$(local_url app)" \
  go test -tags volume -count=1 -run '^TestSeedRestore$' ./internal/ledger/) || fail "seeding"

step restic-password || fail "restic password"
step backup-env || fail "backup.env"
set_env RESTIC_REPOSITORY "$work/repo" backup.env
set_env RESTIC_PASSWORD_FILE "$work/secrets/restic_password" backup.env
set_env PG_CONTAINER "$pg" backup.env
step repo-init || fail "restic init"

rows=$(counts)
amounts=$(balances)
grep -qx 'talent.operation 100000' <<<"$rows" || fail "the volume is not there: $rows"
size=$(sql "SELECT pg_size_pretty(pg_database_size('talent'))")
timed "backup.sh" ./backup.sh

timed "point 1, stop" step restore-stop
SNAPSHOT=$(set -a; . ./backup.env; restic snapshots --tag talent latest --json | sed 's/.*"short_id":"\([0-9a-f]*\)".*/\1/')
step space || fail "space"
timed "point 2, download" step restore-fetch
dump=$(($(wc -c <restauration.dump) / 1000000))
timed "point 3, set aside" step restore-aside
timed "point 4, rights" step roles
timed "point 5, load" step restore-load
timed "point 6, migrate" migrate
timed "point 6, timer" step restore-timer

[ "$(counts)" = "$rows" ] || fail "rows differ: $(diff <(echo "$rows") <(counts))"
[ "$(balances)" = "$amounts" ] || fail "balances differ: $(diff <(echo "$amounts") <(balances))"

echo "== Database $size, dump $dump MB; $(wc -l <<<"$amounts" | tr -d ' ') balances and $(wc -l <<<"$rows" | tr -d ' ') tables identical"
printf '%s\n' "${times[@]}"
echo "Load of this machine: $(uptime | sed 's/.*load average[s]*: //')"
echo OK
