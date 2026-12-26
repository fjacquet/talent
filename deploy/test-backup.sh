#!/usr/bin/env bash
# Backs up, checks and restores a throwaway PostgreSQL with a local restic repository, by running
# backup.sh, restore-check.sh and the commands of README.md. Removes what it creates, and nothing else.
# Needs Docker, Go and restic on PATH.
set -euo pipefail

deploy=$(cd "$(dirname "$0")" && pwd)
. "$deploy/test-lib.sh"
command -v restic >/dev/null || fail "restic is not on PATH: install 0.17 or later (https://github.com/restic/restic/releases)"

id=talent-backup-test-$$-$RANDOM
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

cp -R "$deploy/compose.yaml" "$deploy/sql" "$deploy/backup.sh" "$deploy/restore-check.sh" "$deploy/backup.env.example" "$work/"
sed -e "s|^SHARED_NETWORK=.*|SHARED_NETWORK=$id|" \
    -e "s|^POSTGRES_CONTAINER=.*|POSTGRES_CONTAINER=$pg|" \
    -e "s|^POSTGRES_SUPERUSER=.*|POSTGRES_SUPERUSER=admin|" \
    "$deploy/env.example" >"$work/.env"

# Stand-ins that log each call: restic and docker pass through, curl never leaves this machine.
# systemctl is a function, since the README blocks run in this shell.
mkdir "$work/stubs"
cat >"$work/stubs/restic" <<STUB
#!/bin/sh
echo "\$*" >>"$work/restic.log"
[ "\$1" != forget ] || [ -z "\${FAIL_FORGET:-}" ] || { echo "stub: forget refused" >&2; exit 1; }
exec "$(command -v restic)" "\$@"
STUB
cat >"$work/stubs/docker" <<STUB
#!/bin/sh
echo "\$*" >>"$work/docker.log"
case "\$*" in *pg_dump*) [ -z "\${TRUNCATE_DUMP:-}" ] || { echo PGDMP-half; exit 1; } ;; esac
exec "$(command -v docker)" "\$@"
STUB
cat >"$work/stubs/curl" <<STUB
#!/bin/sh
cat >>"$work/ping.log"
exit \${FAIL_PING:-0}
STUB
chmod +x "$work/stubs/"*
export PATH="$work/stubs:$PATH"
systemctl() { echo "$*" >>"$work/systemctl.log"; }

sql() { docker exec -i "$pg" psql -qtA -v ON_ERROR_STOP=1 -U admin -d "${2:-talent}" -c "$1"; }
counts() { docker exec -i "$pg" psql -qtA -F' ' -U admin -d talent <"$deploy/sql/counts.sql"; }
# Everything a restore must give back, besides the rows.
shape() {
  sql "SELECT 'db', pg_get_userbyid(datdba), datacl FROM pg_database WHERE datname = 'talent'"
  sql "SELECT 'rel', n.nspname, c.relname, pg_get_userbyid(c.relowner), c.relrowsecurity, c.relforcerowsecurity, c.relacl
       FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname IN ('talent', 'public') ORDER BY 2, 3"
  sql "SELECT 'policy', tablename, policyname, qual FROM pg_policies ORDER BY 2, 3"
  sql "SELECT 'schema', nspname, pg_get_userbyid(nspowner), nspacl FROM pg_namespace WHERE nspname IN ('talent', 'public') ORDER BY 2"
}
snapshots() { restic -r "$work/repo" -p "$work/secrets/restic_password" snapshots --tag talent --json | grep -o '"short_id"' | wc -l | tr -d ' '; }
latest() { restic -r "$work/repo" -p "$work/secrets/restic_password" snapshots --tag talent latest --json | sed 's/.*"short_id":"\([0-9a-f]*\)".*/\1/'; }
restore_containers() { "$(command -v docker)" ps -aq --filter name=talent-restore-check; }
# Runs a script of the fake /opt/talent; keeps its status and output.
run() { status=0; out=$("$@" 2>&1) || status=$?; printf '%s\n' "$out"; }

docker network create "$id" >/dev/null
docker run -d --name "$pg" --network "$id" -p 127.0.0.1::5432 -e POSTGRES_USER=admin -e POSTGRES_PASSWORD=throwaway \
  pgvector/pgvector:pg18 >/dev/null
for _ in $(seq 60); do
  docker exec "$pg" pg_isready -q -h 127.0.0.1 -U admin && break
  sleep 1
done
# An instance upgraded from before PostgreSQL 15, as in test-image.sh: the harder case to restore.
sql 'CREATE DATABASE talent' postgres
sql 'ALTER SCHEMA public OWNER TO admin'
cd "$work"

step secrets || fail "secrets"
step roles || fail "roles"
port=$(docker port "$pg" 5432/tcp | sed 's/.*://')
migrate() {
  (cd "$deploy/.." && TALENT_ORIGIN=http://localhost \
    TALENT_MIGRATE_URL="$(sed "s|@$pg:5432/talent|@127.0.0.1:$port/talent?sslmode=disable|" "$work/secrets/owner_url")" \
    go run ./cmd/talent migrate)
}
migrate || fail "migrate"

# The schema has no private table yet: one with forced row-level security and no policy, one with a policy.
sql "SET ROLE talent_owner;
  CREATE TABLE talent.sealed (body text); INSERT INTO talent.sealed VALUES ('a'), ('b'), ('c');
  ALTER TABLE talent.sealed ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
  CREATE TABLE talent.note (author text, body text); INSERT INTO talent.note VALUES ('u1', 'TALENT-MARKER'), ('u2', 'x');
  ALTER TABLE talent.note ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
  CREATE POLICY mine ON talent.note USING (author = current_setting('app.user_id', true));
  GRANT SELECT ON talent.note TO talent_app;"
sql 'CREATE DATABASE neighbour' postgres
sql "CREATE TABLE theirs (body text); INSERT INTO theirs VALUES ('NEIGHBOUR-MARKER')" neighbour

step restic-password || fail "restic password"
before=$(cat secrets/restic_password)
! step restic-password || fail "the restic password was created twice"
[ "$(cat secrets/restic_password)" = "$before" ] || fail "the restic password was changed"

step backup-env || fail "backup.env"
[ "$(ls -l backup.env | cut -c1-10)" = -rw------- ] || fail "backup.env is readable by others"
set_env RESTIC_REPOSITORY "$work/repo" backup.env
set_env RESTIC_PASSWORD_FILE "$work/secrets/restic_password" backup.env
set_env PG_CONTAINER "$pg" backup.env
set_env BACKUP_PING_URL "https://ping.invalid/PING-TOKEN" backup.env
step repo-init || fail "restic init"
# An older day in the repository: without one, restic also keeps a day's first snapshot as the oldest
# of all, and retention could drop nothing here.
echo old | restic -r repo -p secrets/restic_password backup -q --tag talent --stdin --stdin-filename talent.dump \
  --time '2020-01-01 03:00:00'
step first-backup || fail "first backup"
[ "$(snapshots)" = 2 ] || fail "expected 2 snapshots, got $(snapshots)"
grep -qF 'url = "https://ping.invalid/PING-TOKEN"' ping.log || fail "no ping after a success"
step age || fail "snapshot age"

# A second backup on the same day keeps the first one. No secret in the output; a failing ping is
# logged and does not fail the backup.
first=$(latest)
sql 'DELETE FROM talent.sealed'
: >ping.log
FAIL_PING=22 run ./backup.sh
[ "$status" = 0 ] || fail "a failing ping made the backup fail"
grep -q 'BACKUP_PING_URL' <<<"$out" || fail "a failing ping is not logged"
for secret in PING-TOKEN "$before" $(sed 's|.*//[^:]*:\([^@]*\)@.*|\1|' secrets/*_url) "$(cat secrets/backup_password)"; do
  ! grep -qF "$secret" <<<"$out" || fail "backup.sh printed a secret"
done
[ "$(snapshots)" = 3 ] || fail "two backups on one day did not leave two snapshots"
sql 'CREATE DATABASE earlier' postgres
restic -r repo -p secrets/restic_password dump "$first" talent.dump | docker exec -i "$pg" pg_restore --exit-on-error -U admin -d earlier ||
  fail "the earlier snapshot of the day does not restore"
[ "$(sql 'SELECT count(*) FROM talent.sealed' earlier)" = 3 ] || fail "the earlier snapshot does not hold the deleted rows"
sql 'DROP DATABASE earlier' postgres
sql "INSERT INTO talent.sealed VALUES ('a'), ('b'), ('c')"

# A failed dump adds no snapshot, applies no retention and sends no ping.
backup_must_fail() {
  local n
  n=$(snapshots)
  : >ping.log
  : >restic.log
  run ./backup.sh
  [ "$status" != 0 ] || fail "$1: exit 0"
  grep -q 'ÉCHEC de la SAUVEGARDE' <<<"$out" || fail "$1: the failure is not named"
  ! grep -q '^forget' restic.log || fail "$1: retention ran"
  [ "$(snapshots)" = "$n" ] || fail "$1: a snapshot was added"
  [ ! -s ping.log ] || fail "$1: a ping was sent"
}
sql 'ALTER DATABASE talent RENAME TO talent_gone' postgres
backup_must_fail "missing database"
sql 'ALTER DATABASE talent_gone RENAME TO talent' postgres
TRUNCATE_DUMP=1 backup_must_fail "dump cut half way"

# A storage that refuses deletions: the backup is kept and signalled, the failure is named.
n=$(snapshots)
: >ping.log
FAIL_FORGET=1 run ./backup.sh
[ "$status" != 0 ] || fail "a failing retention goes unnoticed"
grep -q 'Sauvegarde RÉUSSIE, mais ÉCHEC de la conservation' <<<"$out" || fail "the two outcomes are not told apart"
[ "$(snapshots)" = "$((n + 1))" ] || fail "failing retention: snapshot lost"
[ -s ping.log ] || fail "failing retention: no ping although the backup succeeded"

# The backup holds talent, and nothing of the other database.
dumped=$(restic -r repo -p secrets/restic_password dump latest talent.dump | docker exec -i "$pg" pg_restore -f -)
grep -q TALENT-MARKER <<<"$dumped" || fail "the backup does not hold the talent rows"
! grep -qE 'NEIGHBOUR-MARKER|theirs' <<<"$dumped" || fail "another database is in the backup"

live=$(counts)
grep -qx 'talent.sealed 3' <<<"$live" && grep -qx 'talent.note 2' <<<"$live" || fail "test rows are missing: $live"
hashes=$(sql 'SELECT rolname, rolpassword FROM pg_authid ORDER BY 1' postgres)
left=$(restore_containers)
: >docker.log
run step restore-check
[ "$status" = 0 ] || fail "restore check"
# Read before the test's own queries are logged.
! grep "^exec .*$pg" docker.log | grep -v 'printenv POSTGRES_USER' || fail "restore-check ran something on the live instance"
[ "$(grep -E '^(talent|public)\.' <<<"$out")" = "$live" ] || fail "restored counts differ from: $live"
grep -q "Instantané $(latest) du 2" <<<"$out" || fail "the snapshot and its time are not printed"
grep -q '^run .*--network none .*--memory 512m' docker.log || fail "the throwaway container is not isolated"
[ "$(restore_containers)" = "$left" ] || fail "the throwaway container is still there"
[ "$(sql 'SELECT rolname, rolpassword FROM pg_authid ORDER BY 1' postgres)" = "$hashes" ] || fail "the live roles changed"

# A snapshot that does not restore: failure, and nothing left behind.
echo garbage | restic -r repo -p secrets/restic_password backup -q --tag talent --stdin --stdin-filename talent.dump
bad=$(latest)
run ./restore-check.sh
[ "$status" != 0 ] || fail "a broken dump passes the restore check"
[ "$(restore_containers)" = "$left" ] || fail "the throwaway container is left after a failure"

# The real restore, after damage.
good=$(restic -r repo -p secrets/restic_password snapshots --tag talent --json | tr '{' '\n' |
  sed -n 's/.*"short_id":"\([0-9a-f]*\)".*/\1/p' | grep -v "$bad" | tail -n 1)
# Each snapshot object nests a summary, so the ids come out in the order of the snapshots: oldest first.
want=$(shape)
sql "DELETE FROM talent.sealed; CREATE TABLE talent.intruder (x int); ALTER TABLE talent.note NO FORCE ROW LEVEL SECURITY"

step restore-stop || fail "stop"
SNAPSHOT=deadbeef
! step restore-fetch || fail "an unknown snapshot was accepted"
SNAPSHOT=$bad
! step restore-fetch || fail "a broken dump was accepted"
! step restore-aside || fail "the database was set aside without a usable dump"
SNAPSHOT=$good
step restore-fetch || fail "fetch"
! step restore-load || fail "loading over the database in place succeeded"
[ "$(sql "SELECT to_regclass('talent.intruder')")" = talent.intruder ] || fail "a failed load changed the database"

# Set aside, then change one's mind.
step restore-aside || fail "set aside"
step roles || fail "roles for the new database"
step restore-undo || fail "undo"
[ "$(sql "SELECT to_regclass('talent.intruder')")" = talent.intruder ] || fail "undo did not give the database back"
step restore-undo || fail "a second undo fails"
[ "$(sql "SELECT to_regclass('talent.intruder')")" = talent.intruder ] || fail "a second undo dropped the database"

step restore-aside || fail "set aside"
! step restore-aside || fail "talent_old was overwritten"
step roles || fail "roles for the new database"
! step restore-drop || fail "talent_old was dropped before the load"
step restore-load || fail "load"
[ "$(counts)" = "$live" ] || fail "counts after restore: $(counts)"
[ "$(shape)" = "$want" ] || fail "owners, grants or policies differ: $(diff <(echo "$want") <(shape))"
[ "$(sql 'SELECT body FROM theirs' neighbour)" = NEIGHBOUR-MARKER ] || fail "the other database changed"
got=$(docker exec -e PGPASSWORD="$(sed 's|.*//[^:]*:\([^@]*\)@.*|\1|' secrets/app_url)" "$pg" \
  psql -qtA -h 127.0.0.1 -U talent_app -d talent -c "SET app.user_id = 'u1'; SELECT body FROM note")
[ "$got" = TALENT-MARKER ] || fail "the app role does not see its row, and only it: $got"
migrate || fail "migrate after restore"
step restore-drop || fail "drop"
[ "$(sql "SELECT count(*) FROM pg_database WHERE datname = 'talent_old'" postgres)" = 0 ] || fail "talent_old is still there"
[ ! -e restauration.dump ] || fail "the clear-text dump is left behind"
grep -qx 'stop talent-backup.timer' systemctl.log || fail "the timer was not stopped"
echo OK
