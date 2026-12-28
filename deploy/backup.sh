#!/usr/bin/env bash
# Hourly backup of the talent database only, then retention. Settings: backup.env, next to this script.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
set -a
. "$here/backup.env"
set +a
: "${RESTIC_REPOSITORY:?}" "${RESTIC_PASSWORD_FILE:?}" "${PG_CONTAINER:?}"

# --stdin-from-command: if pg_dump fails, restic keeps no snapshot. Not compressed by pg_dump: restic
# compresses, and then stores only what changed since the hour before.
restic backup --tag talent --stdin-filename talent.dump --stdin-from-command -- \
  docker exec "$PG_CONTAINER" pg_dump -U talent_backup -Fc -Z0 talent || {
  echo "ÉCHEC de la SAUVEGARDE : aucun instantané ajouté, aucun ancien supprimé." >&2
  exit 1
}

# Signalled before retention: the alert means "no recent backup", and a storage that refuses deletions
# must not silence it for ever.
if [ -n "${BACKUP_PING_URL:-}" ]; then
  # On standard input: the URL holds a token, and ps shows a command line to every user of the host.
  printf 'url = "%s"\n' "$BACKUP_PING_URL" | curl -fsS --max-time 30 --retry 3 -o /dev/null -K - ||
    echo "AVERTISSEMENT : sauvegarde réussie, mais l'appel à BACKUP_PING_URL a échoué." >&2
fi

# The time shown in the settings. A database older than the function only draws the warning.
docker exec -e PGOPTIONS='-c statement_timeout=10s' "$PG_CONTAINER" psql -qtA -v ON_ERROR_STOP=1 -U talent_backup -d talent \
  -c 'SELECT talent.record_backup()' >/dev/null ||
  echo "AVERTISSEMENT : sauvegarde réussie, mais elle n'est pas notée dans la base (Réglages)." >&2

# --group-by tags: one set across servers. By host, those of a server that was left would be kept for ever.
# --keep-within: a manual backup after an incident must not replace the good snapshot of the same day.
restic forget --retry-lock 30m --tag talent --group-by tags --keep-within 7d --keep-daily 14 --keep-weekly 8 --keep-monthly 12 --prune || {
  echo "Sauvegarde RÉUSSIE, mais ÉCHEC de la conservation (restic forget --prune) : les anciens instantanés restent." >&2
  exit 1
}
echo "Sauvegarde et conservation réussies."
