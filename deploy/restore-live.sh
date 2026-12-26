#!/usr/bin/env bash
# Rebuild Renoxium's data folder from the continuous backup (Litestream) and
# the off-site copies of uploads, for example on a new server.
#
# Restores platform.db and accounts.db, then the live data of every app that
# platform.db lists, into DEST (new or empty), checks every database with
# SQLite's integrity_check and has the renoxium binary open every live app of
# the copy (renoxium restore-check). It never touches /var/lib/renoxium:
# moving DEST into place is a separate, deliberate step (docs/deploy-ubuntu.md).
#
# Usage: restore-live.sh [--no-files] DEST [TIMESTAMP]
#   TIMESTAMP  restore to that moment instead of the latest, e.g.
#              2026-12-24T09:30:00Z (any moment of the last 7 days).
#   --no-files skip images and private uploads (a quick drill).
set -euo pipefail
umask 077

FILES=1
if [ "${1:-}" = "--no-files" ]; then FILES=0; shift; fi
DEST="${1:?usage: restore-live.sh [--no-files] DEST [TIMESTAMP]}"
TS="${2:-}"
BIN="${RENOXIUM_BIN:-/opt/renoxium/renoxium}"
LS_ENV="${LITESTREAM_ENV_FILE:-/etc/renoxium/litestream.env}"
ENV_FILE="${RENOXIUM_ENV_FILE:-/etc/renoxium/env}"

if [ -e "$DEST" ] && [ -n "$(ls -A "$DEST")" ]; then
  echo "restore-live: $DEST is not empty" >&2
  exit 1
fi
mkdir -p "$DEST/apps"
set -a
# shellcheck disable=SC1090
. "$LS_ENV"
set +a

args=()
[ -z "$TS" ] || args=(-timestamp "$TS")

# restore REPLICA-PATH: one database, from its path in the bucket to the same
# path under DEST. The config names it alone, so this also works for apps
# Litestream found by watching the apps folder.
restore() {
  local rel="$1"
  litestream restore -config - -if-replica-exists "${args[@]}" -o "$DEST/$rel" "/var/lib/renoxium/$rel" <<CONF
access-key-id: \${LITESTREAM_ACCESS_KEY_ID}
secret-access-key: \${LITESTREAM_SECRET_ACCESS_KEY}
endpoint: \${LITESTREAM_ENDPOINT}
bucket: \${LITESTREAM_BUCKET}
region: auto
dbs:
  - path: /var/lib/renoxium/$rel
    replica:
      type: s3
      path: $rel
CONF
}

restore platform.db
restore accounts.db
[ -f "$DEST/platform.db" ] || { echo "restore-live: no platform.db in the backup" >&2; exit 1; }
n=0
while IFS= read -r app; do
  # App names are letters, digits and dashes; anything else is not a name.
  [[ "$app" =~ ^[a-z0-9-]+$ ]] || { echo "restore-live: skipping odd app name: $app" >&2; continue; }
  mkdir -p "$DEST/apps/$app"
  restore "apps/$app/live.db"
  [ -f "$DEST/apps/$app/live.db" ] && n=$((n + 1))
done < <(sqlite3 "$DEST/platform.db" 'SELECT name FROM apps ORDER BY name')
echo "restore-live: platform.db, accounts.db and $n live app databases restored"

if [ "$FILES" = 1 ]; then
  if [ -z "${RENOXIUM_BACKUP_REMOTE:-}" ] && [ -r "$ENV_FILE" ]; then
    RENOXIUM_BACKUP_REMOTE="$(sed -n 's/^RENOXIUM_BACKUP_REMOTE=//p' "$ENV_FILE" | tail -n1)"
  fi
  if [ -n "${RENOXIUM_BACKUP_REMOTE:-}" ]; then
    REMOTE="${RENOXIUM_BACKUP_REMOTE%/}"
    rclone copy "$REMOTE/files" "$DEST/files"
    rclone copy "$REMOTE/private" "$DEST/apps"
    echo "restore-live: images and private uploads copied from $REMOTE"
  else
    echo "restore-live: RENOXIUM_BACKUP_REMOTE is not set: images and private uploads were not restored" >&2
  fi
fi

bad=0
while IFS= read -r -d '' db; do
  result="$(sqlite3 "$db" 'PRAGMA integrity_check;' 2>&1 | head -n3)"
  if [ "$result" != "ok" ]; then
    echo "restore-live: damaged: ${db#"$DEST"/}: $result"
    bad=1
  fi
done < <(find "$DEST" -name '*.db' -print0)
[ "$bad" = 0 ] || exit 1
"$BIN" -data "$DEST" restore-check
echo "restore-live: OK. $DEST holds the restored data; preview.key is not in it (see docs/deploy-ubuntu.md)."
