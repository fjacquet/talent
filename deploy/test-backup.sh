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
  docker rm -f -v "$pg" "talent-restore-check-$$-leftover" "$id-talent-restore-check-other" >/dev/null 2>&1 || true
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
case "\$*" in exec*POSTGRES_USER*) [ -z "\${FAIL_USER_PROBE:-}" ] || exit 1 ;; esac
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
  sql "SELECT 'default', pg_get_userbyid(d.defaclrole), n.nspname, d.defaclobjtype, d.defaclacl
       FROM pg_default_acl d LEFT JOIN pg_namespace n ON n.oid = d.defaclnamespace ORDER BY 2, 3, 4"
  sql "SELECT 'schema', nspname, pg_get_userbyid(nspowner), nspacl FROM pg_namespace WHERE nspname IN ('talent', 'public') ORDER BY 2"
}
snapshots() { restic -r "$work/repo" -p "$work/secrets/restic_password" snapshots --tag talent --json | grep -o '"short_id"' | wc -l | tr -d ' '; }
latest() { restic -r "$work/repo" -p "$work/secrets/restic_password" snapshots --tag talent latest --json | sed 's/.*"short_id":"\([0-9a-f]*\)".*/\1/'; }
restore_containers() { "$(command -v docker)" ps -aq --filter name=talent-restore-check; }
# When the database says the last backup was.
recorded() { sql 'SELECT at FROM talent.last_backup'; }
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
set_env RESTORE_PING_URL "https://ping.invalid/CHECK-TOKEN" backup.env
step repo-init || fail "restic init"
# An older day in the repository: without one, restic also keeps a day's first snapshot as the oldest
# of all, and retention could drop nothing here.
echo old | restic -r repo -p secrets/restic_password backup -q --tag talent --stdin --stdin-filename talent.dump \
  --time '2020-01-01 03:00:00'
step first-backup || fail "first backup"
[ "$(snapshots)" = 2 ] || fail "expected 2 snapshots, got $(snapshots)"
grep -qF 'url = "https://ping.invalid/PING-TOKEN"' ping.log || fail "no ping after a success"
step age || fail "snapshot age"
at=$(recorded)
[ -n "$at" ] || fail "the first backup is not recorded"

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
[ "$(recorded)" != "$at" ] || fail "the time of the last backup did not move"
# A database that refuses the call, or has no such function yet: a warning, and the backup is good.
at=$(recorded)
for broken in 'REVOKE EXECUTE ON FUNCTION talent.record_backup() FROM talent_backup' \
  'ALTER FUNCTION talent.record_backup() RENAME TO record_backup_later'; do
  sql "$broken"
  : >ping.log
  run ./backup.sh
  [ "$status" = 0 ] || fail "$broken: the backup failed"
  grep -q "AVERTISSEMENT : .*n'est pas notée" <<<"$out" || fail "$broken: no warning"
  [ -s ping.log ] || fail "$broken: no ping"
  [ "$(recorded)" = "$at" ] || fail "$broken: the time moved"
done
sql 'ALTER FUNCTION talent.record_backup_later() RENAME TO record_backup;
  GRANT EXECUTE ON FUNCTION talent.record_backup() TO talent_backup'

# A lock on the table, which lets the dump read and holds the writing: the call gives up, the backup goes on.
sql "BEGIN; LOCK TABLE talent.last_backup IN EXCLUSIVE MODE; SELECT pg_sleep(60); COMMIT" >/dev/null 2>&1 &
holder=$!
for _ in $(seq 50); do
  [ -n "$(sql "SELECT 1 FROM pg_locks WHERE mode = 'ExclusiveLock' AND relation = 'talent.last_backup'::regclass AND granted")" ] && break
  sleep 0.2
done
began=$SECONDS
run ./backup.sh
[ "$status" = 0 ] || fail "a lock made the backup fail"
[ "$((SECONDS - began))" -lt 40 ] || fail "a lock holds the backup up for $((SECONDS - began)) s"
grep -q "AVERTISSEMENT : .*n'est pas notée" <<<"$out" || fail "locked: no warning"
[ "$(recorded)" = "$at" ] || fail "locked: the time moved"
sql "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE query LIKE '%pg_sleep(60)%' AND pid <> pg_backend_pid()" >/dev/null
wait "$holder" || true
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
  [ "$1" = "missing database" ] || at=$(recorded)
  : >ping.log
  : >restic.log
  run ./backup.sh
  [ "$status" != 0 ] || fail "$1: exit 0"
  grep -q 'ÉCHEC de la SAUVEGARDE' <<<"$out" || fail "$1: the failure is not named"
  ! grep -q '^forget' restic.log || fail "$1: retention ran"
  [ "$(snapshots)" = "$n" ] || fail "$1: a snapshot was added"
  [ ! -s ping.log ] || fail "$1: a ping was sent"
  # The renamed database is read once it has its name back.
  [ "$1" = "missing database" ] || [ "$(recorded)" = "$at" ] || fail "$1: recorded as a backup"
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

# A move to another server changes the host name, and retention must still reach the snapshots of the
# old one. A repository apart, with days and months enough to fill every rule: the 2020 one is old
# enough to go.
moved() { restic -r "$work/moved" -p "$work/secrets/restic_password" "$@"; }
earlier() { echo old | moved backup -q --tag talent --host "$1" --stdin --stdin-filename talent.dump --time "$2 03:00:00"; }
moved init >/dev/null
earlier old-server 2020-01-01
for day in 2021-{01..12}-01 2021-12-02 2021-12-03; do earlier new-server "$day"; done
set_env RESTIC_REPOSITORY "$work/moved" backup.env
run ./backup.sh
[ "$status" = 0 ] || fail "backup after a move"
! moved snapshots --json | grep -q '"hostname":"old-server"' ||
  fail "a snapshot taken before a move is kept for ever"
# Nobody watches the monthly check: meeting the hourly backup, either one waits for the other's lock.
(sleep 10; echo old) | moved backup -q --tag talent --stdin --stdin-filename talent.dump &
holder=$!
for _ in $(seq 50); do
  [ -n "$(moved list locks --no-lock -q)" ] && break
  sleep 0.2
done
[ -n "$(moved list locks --no-lock -q)" ] || fail "no lock to meet"
run ./backup.sh
[ "$status" = 0 ] || fail "retention does not wait for the lock of a reader"
wait "$holder"
set_env RESTIC_REPOSITORY "$work/repo" backup.env

# The backup holds talent, and nothing of the other database.
dumped=$(restic -r repo -p secrets/restic_password dump latest talent.dump | docker exec -i "$pg" pg_restore -f -)
grep -q TALENT-MARKER <<<"$dumped" || fail "the backup does not hold the talent rows"
! grep -qE 'NEIGHBOUR-MARKER|theirs' <<<"$dumped" || fail "another database is in the backup"

live=$(counts)
grep -qx 'talent.sealed 3' <<<"$live" && grep -qx 'talent.note 2' <<<"$live" || fail "test rows are missing: $live"
hashes=$(sql 'SELECT rolname, rolpassword FROM pg_authid ORDER BY 1' postgres)
left=$(restore_containers)
: >docker.log
: >restic.log
: >ping.log
run step restore-check
[ "$status" = 0 ] || fail "restore check"
[ "$(cat ping.log)" = 'url = "https://ping.invalid/CHECK-TOKEN"' ] || fail "no ping of its own after a good restore check"
! grep -q CHECK-TOKEN <<<"$out" || fail "restore-check.sh printed a secret"
[ "$(grep -cE '^(snapshots|dump) --retry-lock ' restic.log)" = 2 ] || fail "the restore check does not wait for a lock"
# Read before the test's own queries are logged.
! grep "^exec .*$pg" docker.log | grep -v 'sh -c echo "${POSTGRES_USER:-postgres}"$' || fail "restore-check ran something on the live instance"
[ "$(grep -E '^(talent|public)\.' <<<"$out")" = "$live" ] || fail "restored counts differ from: $live"
grep -q "Instantané $(latest) du 2" <<<"$out" || fail "the snapshot and its time are not printed"
grep -q '^run .*--network none .*--memory 512m' docker.log || fail "the throwaway container is not isolated"
grep -q '^run .*--cpus 1 --oom-score-adj 1000 ' docker.log || fail "the throwaway container can starve its neighbours"
[ "$(restore_containers)" = "$left" ] || fail "the throwaway container is still there"
[ "$(sql 'SELECT rolname, rolpassword FROM pg_authid ORDER BY 1' postgres)" = "$hashes" ] || fail "the live roles changed"

good=$(latest)

# A power loss or a kill leaves a stopped throwaway instance holding a copy of the database: the next
# check removes it with its volume, and nothing that another application runs on the server.
leftover=talent-restore-check-$$-leftover
other=$id-talent-restore-check-other
docker run --name "$leftover" pgvector/pgvector:pg18 true >/dev/null
docker run --name "$other" pgvector/pgvector:pg18 true >/dev/null
volume=$(docker inspect -f '{{range .Mounts}}{{.Name}}{{end}}' "$leftover")
[ -n "$volume" ] || fail "the leftover has no volume"
run ./restore-check.sh
[ "$status" = 0 ] || fail "restore check with a leftover"
! docker inspect "$leftover" >/dev/null 2>&1 || fail "the leftover of an earlier check is kept"
! docker volume inspect "$volume" >/dev/null 2>&1 || fail "the leftover's copy of the database is kept"
docker inspect "$other" >/dev/null 2>&1 || fail "a container of another name was removed"
docker rm -f -v "$other" >/dev/null

# A docker error is not "POSTGRES_USER is unset", and a database without Talent's tables is not a success.
FAIL_USER_PROBE=1 run ./restore-check.sh
[ "$status" != 0 ] && ! grep -q Disque <<<"$out" || fail "a docker error was taken for an unset POSTGRES_USER"
docker exec "$pg" pg_dump -U admin -Fc neighbour |
  restic -r repo -p secrets/restic_password backup -q --tag talent --stdin --stdin-filename talent.dump
run ./restore-check.sh
[ "$status" != 0 ] && grep -q 'ne contient pas les tables' <<<"$out" || fail "a dump without talent.currency passes"
[ "$(restore_containers)" = "$left" ] || fail "the throwaway container is left after a failure"

# A snapshot that does not restore: failure, and nothing left behind.
echo garbage | restic -r repo -p secrets/restic_password backup -q --tag talent --stdin --stdin-filename talent.dump
bad=$(latest)
: >ping.log
run ./restore-check.sh
[ "$status" != 0 ] || fail "a broken dump passes the restore check"
[ ! -s ping.log ] || fail "a ping was sent after a failed restore check"
[ "$(restore_containers)" = "$left" ] || fail "the throwaway container is left after a failure"

databases() { sql "SELECT datname FROM pg_database WHERE NOT datistemplate ORDER BY 1" postgres; }
set_aside() { databases | grep -E "^talent_$1_[0-9]{8}_[0-9]{6}$" || true; }
intruder() { sql "SELECT to_regclass('talent.intruder')" "${1:-talent}"; }
# A drop that must be refused, and leaves every database in place.
refused() {
  local before
  before=$(databases)
  SUPPRIMER=$1
  ! step restore-drop || fail "$2"
  [ "$(databases)" = "$before" ] || fail "$2: a database is gone"
}

# The real restore, after damage.
want=$(shape)
sql "DELETE FROM talent.sealed; CREATE TABLE talent.intruder (x int); ALTER TABLE talent.note NO FORCE ROW LEVEL SECURITY"

# A dump left by an earlier attempt never passes for the chosen snapshot.
echo stale >restauration.dump
: >docker.log
step restore-stop || fail "stop"
[ ! -e restauration.dump ] || fail "a stale dump survives the first step"
grep -qx 'compose rm --stop --force talent' docker.log || fail "the app container is not removed"
echo stale >restauration.dump
unset SNAPSHOT
! step restore-fetch || fail "a missing SNAPSHOT was accepted"
[ ! -e restauration.dump ] || fail "a stale dump passes for the chosen snapshot"
SNAPSHOT=deadbeef
! step restore-fetch || fail "an unknown snapshot was accepted"
SNAPSHOT=$bad
! step restore-fetch || fail "a broken dump was accepted"
! step restore-aside || fail "the database was set aside without a usable dump"
SNAPSHOT=$good
step restore-fetch || fail "fetch"
! step restore-load || fail "loading over the database in place succeeded"
[ "$(intruder)" = talent.intruder ] || fail "a failed load changed the database"

# A load that fails, then the migration: talent has its tables again, but no data. The copy stays.
head -c 100 restauration.dump >cut && mv cut restauration.dump
run step restore-aside
[ "$status" = 0 ] || fail "set aside"
first=$(set_aside avant)
grep -q "Base mise de côté : $first" <<<"$out" || fail "the name of the database set aside is not printed"
step roles || fail "roles for the new database"
! step restore-load || fail "a truncated dump loads"
migrate || fail "migrate after a failed load"
refused "$first" "the only copy was dropped after a failed load"

# Start again from the first step: the database that never got its data must not pass for a copy.
sleep 1
step restore-stop || fail "stop again"
step restore-fetch || fail "fetch again"
step restore-aside || fail "set the empty database aside"
[ "$(set_aside avant)" = "$first" ] || fail "an empty database is named like a copy: $(set_aside avant | tr '\n' ' ')"
empty=$(set_aside vide)
[ -n "$empty" ] || fail "the empty database is not set aside as empty"
step roles || fail "roles for the new database"
REPRENDRE=$empty
! step restore-undo || fail "an empty database was taken back"

# Give up: the empty database is set aside, the first one comes back. Nothing is dropped.
REPRENDRE=talent_avant_20000101_000000
before=$(databases)
! step restore-undo || fail "an unknown database was taken back"
[ "$(databases)" = "$before" ] || fail "a refused undo renamed something"
REPRENDRE=neighbour
! step restore-undo || fail "the neighbour database was renamed to talent"
REPRENDRE=$first
step restore-undo || fail "undo"
[ "$(intruder)" = talent.intruder ] || fail "undo did not give the database back"
[ -n "$(set_aside ecarte)" ] || fail "undo did not keep the database it replaced"
[ ! -e restauration.dump ] || fail "undo leaves the clear-text dump"

# A full new restore with that leftover still there.
leftover=$(set_aside ecarte)
step restore-fetch || fail "fetch"
step restore-aside || fail "a leftover blocks a new restore"
second=$(set_aside avant)
step roles || fail "roles for the new database"
step restore-load || fail "load"
[ ! -e restauration.dump ] || fail "the clear-text dump is left behind"
run step restore-load
[ "$status" = 0 ] && grep -q 'déjà fait' <<<"$out" || fail "a second load does not say that it is done"
[ "$(counts)" = "$live" ] || fail "counts after restore: $(counts)"
[ "$(shape)" = "$want" ] || fail "owners, grants or policies differ: $(diff <(echo "$want") <(shape))"
[ "$(sql 'SELECT body FROM theirs' neighbour)" = NEIGHBOUR-MARKER ] || fail "the other database changed"
got=$(docker exec -e PGPASSWORD="$(sed 's|.*//[^:]*:\([^@]*\)@.*|\1|' secrets/app_url)" "$pg" \
  psql -qtA -h 127.0.0.1 -U talent_app -d talent -c "SET app.user_id = 'u1'; SELECT body FROM note")
[ "$got" = TALENT-MARKER ] || fail "the app role does not see its row, and only it: $got"
migrate || fail "migrate after restore"
step restore-timer || fail "timer"
[ "$(set_aside ecarte)" = "$leftover" ] || fail "the leftover is gone"

# Give up after the family has written in the restored database: the new rows stay, set aside.
sql "INSERT INTO talent.sealed VALUES ('NEW-ROW')"
sleep 1
REPRENDRE=$second
step restore-undo || fail "undo after new rows"
[ "$(intruder)" = talent.intruder ] || fail "undo did not give the database back"
kept=$(set_aside ecarte | grep -vx "$leftover")
[ "$(sql "SELECT count(*) FROM talent.sealed WHERE body = 'NEW-ROW'" "$kept")" = 1 ] || fail "the new rows are lost"

# Point 3 skipped on a restored database: the load refuses, and does not mark it as loading.
echo stale >restauration.dump
! step restore-load || fail "loading over a restored database succeeded"
[ "$(sql "SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = 'talent'" postgres)" = rechargée ] ||
  fail "the mark of the restored database changed"
rm restauration.dump

# Only a database set aside by this procedure can be dropped.
sql 'CREATE DATABASE talent_old' postgres
for name in "" talent neighbour talent_old; do
  refused "$name" "SUPPRIMER='$name' was accepted"
done
run step restore-list
[ "$status" = 0 ] && grep -q "$kept" <<<"$out" && grep -q "$leftover" <<<"$out" || fail "the list is incomplete"
! grep -qE 'neighbour|talent_old' <<<"$out" || fail "the list offers other databases"
SUPPRIMER=$leftover
step restore-drop || fail "drop"
! databases | grep -qx "$leftover" || fail "$leftover is still there"
databases | grep -qx "$kept" || fail "another copy was dropped"
# The databases that a Renoncer or a failed attempt left can be cleaned up too.
for SUPPRIMER in "$empty" "$kept"; do
  step restore-drop || fail "drop $SUPPRIMER"
  ! databases | grep -qx "$SUPPRIMER" || fail "$SUPPRIMER is still there"
done

grep -qx 'disable --now talent-backup.timer' systemctl.log || fail "the timer was not disabled"
grep -qx 'stop talent-backup.service' systemctl.log || fail "a running backup is not stopped"
grep -qx 'enable --now talent-backup.timer' systemctl.log || fail "the timer is not enabled again"
echo OK
