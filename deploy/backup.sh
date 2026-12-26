#!/usr/bin/env bash
# Nightly backup of the talent database only, then retention. Settings: backup.env, next to this script.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
set -a
. "$here/backup.env"
set +a
: "${RESTIC_REPOSITORY:?}" "${RESTIC_PASSWORD_FILE:?}" "${PG_CONTAINER:?}"

# --stdin-from-command: if pg_dump fails, restic keeps no snapshot.
restic backup --tag talent --stdin-filename talent.dump --stdin-from-command -- \
  docker exec "$PG_CONTAINER" pg_dump -U talent_backup -Fc talent || {
  echo "ÉCHEC de la SAUVEGARDE : aucun instantané ajouté, aucun ancien supprimé." >&2
  exit 1
}

restic forget --tag talent --keep-daily 14 --keep-weekly 8 --keep-monthly 12 --prune || {
  echo "Sauvegarde RÉUSSIE, mais ÉCHEC de la conservation (restic forget --prune) : les anciens instantanés restent." >&2
  exit 1
}
echo "Sauvegarde et conservation réussies."

if [ -n "${BACKUP_PING_URL:-}" ]; then
  # On standard input: the URL holds a token, and ps shows a command line to every user of the host.
  printf 'url = "%s"\n' "$BACKUP_PING_URL" | curl -fsS --max-time 30 --retry 3 -o /dev/null -K - ||
    echo "AVERTISSEMENT : sauvegarde réussie, mais l'appel à BACKUP_PING_URL a échoué." >&2
fi
