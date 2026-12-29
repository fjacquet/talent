#!/usr/bin/env bash
# Restores the latest snapshot into a throwaway PostgreSQL and counts the rows of every table.
# Reads the image and superuser name of the live instance, and writes nothing to it.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
set -a
. "$here/backup.env"
set +a
: "${RESTIC_REPOSITORY:?}" "${RESTIC_PASSWORD_FILE:?}" "${PG_CONTAINER:?}"

fail() { echo "ÉCHEC de la vérification : $*" >&2; exit 1; }

# --retry-lock: this may run while the hourly backup applies retention, which locks the repository.
json=$(restic snapshots --retry-lock 30m --tag talent latest --json)
id=$(sed -n 's/.*"short_id":"\([0-9a-f]*\)".*/\1/p' <<<"$json")
[ -n "$id" ] || fail "aucun instantané avec l'étiquette talent"
time=$(sed -n 's/.*"time":"\([^"]*\)".*/\1/p' <<<"$json")
bytes=$(sed -n 's/.*"total_bytes_processed":\([0-9]*\).*/\1/p' <<<"$json")
echo "Instantané $id du $time"

image=$(docker inspect -f '{{.Image}}' "$PG_CONTAINER")
# The dump names the superuser as an owner: the throwaway instance needs the same one.
# The default is applied inside the container, so that a docker error still stops the script.
superuser=$(docker exec "$PG_CONTAINER" sh -c 'echo "${POSTGRES_USER:-postgres}"')

# A power loss or a kill leaves a stopped instance holding a copy of the database. Anchored: only names
# that start as ours do, on a server that others share. A check under way is running, and is left alone.
for old in $(docker ps -aq --filter 'name=^/?talent-restore-check-' --filter status=exited); do
  docker rm -f -v "$old" >/dev/null || true
done

name=talent-restore-check-$$-$RANDOM
trap 'docker rm -f -v "$name" >/dev/null 2>&1 || true' EXIT
POSTGRES_PASSWORD=$(openssl rand -hex 32)
export POSTGRES_PASSWORD
# It runs unattended on a shared server: one core at most, and the first process killed if memory runs out.
docker run -d --name "$name" --network none --memory 512m --memory-swap 512m --cpus 1 --oom-score-adj 1000 \
  -e POSTGRES_PASSWORD -e POSTGRES_USER="$superuser" "$image" >/dev/null
# Over TCP: the temporary server that initialises the cluster only listens on its socket.
for _ in $(seq 60); do
  docker exec "$name" pg_isready -q -h 127.0.0.1 -U "$superuser" && break
  sleep 1
done
docker exec "$name" pg_isready -q -h 127.0.0.1 -U "$superuser" || fail "le PostgreSQL jetable ne démarre pas"

# shortcut: the restored size is guessed as 3 times the dump, plus 1 GB; measure it if this refuses wrongly.
free_kb=$(docker exec "$name" df -Pk /var/lib/postgresql | awk 'NR == 2 {print $4}')
need_kb=$((1048576 + ${bytes:-0} * 3 / 1024))
echo "Disque : $((free_kb / 1024)) Mo libres, $((need_kb / 1024)) Mo demandés"
[ "$free_kb" -ge "$need_kb" ] || fail "pas assez de disque pour restaurer"

export OWNER_PASSWORD APP_PASSWORD AUTH_PASSWORD BACKUP_PASSWORD
for v in OWNER_PASSWORD APP_PASSWORD AUTH_PASSWORD BACKUP_PASSWORD; do
  printf -v "$v" %s "$(openssl rand -hex 32)"
done
{
  printf '\\getenv %s\n' 'owner_password OWNER_PASSWORD' 'app_password APP_PASSWORD' \
    'auth_password AUTH_PASSWORD' 'backup_password BACKUP_PASSWORD'
  cat "$here/sql/roles.sql"
} | docker exec -i -e OWNER_PASSWORD -e APP_PASSWORD -e AUTH_PASSWORD -e BACKUP_PASSWORD \
  "$name" psql -q -U "$superuser" -d postgres

restic dump --retry-lock 30m "$id" talent.dump |
  docker exec -i "$name" pg_restore --exit-on-error -U "$superuser" -d talent ||
  fail "l'instantané $id ne se restaure pas"

echo "Lignes par table :"
counts=$(docker exec -i "$name" psql -qtA -F' ' -v ON_ERROR_STOP=1 -U "$superuser" -d talent <"$here/sql/counts.sql")
printf '%s\n' "$counts"
grep -q '^talent\.currency ' <<<"$counts" || fail "l'instantané $id ne contient pas les tables de Talent"
echo "Vérification réussie : instantané $id du $time"

if [ -n "${RESTORE_PING_URL:-}" ]; then
  # On standard input: the URL holds a token, and ps shows a command line to every user of the host.
  printf 'url = "%s"\n' "$RESTORE_PING_URL" | curl -fsS --max-time 30 --retry 3 -o /dev/null -K - ||
    echo "AVERTISSEMENT : vérification réussie, mais l'appel à RESTORE_PING_URL a échoué." >&2
fi
