#!/usr/bin/env bash
# Consistent backup of every Renoxium SQLite database while the server runs.
# Usage: backup.sh [data-dir] [backup-root] [days-to-keep]
set -euo pipefail
# Archives hold every visitor account and order: readable by root only.
umask 077

DATA="${1:-/var/lib/renoxium}"
ROOT="${2:-/var/backups/renoxium}"
KEEP_DAYS="${3:-14}"
STAMP="$(date -u +%Y%m%d-%H%M%S)"
DEST="$ROOT/$STAMP"

mkdir -p "$DEST"
cd "$DATA"
# .backup reads through SQLite, so it is safe while the databases are in use.
# Preview databases are throwaway copies of live data and are skipped.
find . -name '*.db' ! -name 'preview.db' -print0 | while IFS= read -r -d '' db; do
  mkdir -p "$DEST/$(dirname "$db")"
  sqlite3 "$db" ".backup '$DEST/$db'"
done
tar -C "$ROOT" -czf "$ROOT/renoxium-$STAMP.tar.gz" "$STAMP"
rm -rf "$DEST"
find "$ROOT" -name 'renoxium-*.tar.gz' -mtime +"$KEEP_DAYS" -delete
ARCHIVE="$ROOT/renoxium-$STAMP.tar.gz"
echo "$ARCHIVE"
# The server's monitor reads these stamps (it cannot read the root-only
# backup folder) and alerts the operators when backups stop.
stamp() { date -u +%s > "$DATA/$1.tmp" && chmod 644 "$DATA/$1.tmp" && mv "$DATA/$1.tmp" "$DATA/$1"; }
stamp .last-backup

# Off-site copy: set RENOXIUM_BACKUP_REMOTE (an rclone remote and path, e.g.
# "r2:renoxium-backups") in /etc/renoxium/env and configure that remote with
# `sudo rclone config`. Database archives go to <remote>/db and are kept 30
# days there; uploaded images go to <remote>/files and visitors' private
# uploads to <remote>/private. Stored files never change, so only new ones
# are sent.
ENV_FILE="${RENOXIUM_ENV_FILE:-/etc/renoxium/env}"
if [ -z "${RENOXIUM_BACKUP_REMOTE:-}" ] && [ -r "$ENV_FILE" ]; then
  RENOXIUM_BACKUP_REMOTE="$(sed -n 's/^RENOXIUM_BACKUP_REMOTE=//p' "$ENV_FILE" | tail -n1)"
fi
if [ -n "${RENOXIUM_BACKUP_REMOTE:-}" ]; then
  REMOTE="${RENOXIUM_BACKUP_REMOTE%/}"
  if ! command -v rclone >/dev/null; then
    echo "RENOXIUM_BACKUP_REMOTE is set but rclone is not installed: sudo apt-get install -y rclone" >&2
    exit 1
  fi
  # The copies hold every customer's data: they should be encrypted before
  # they leave the server (a "crypt" remote, docs/deploy-ubuntu.md,
  # "Encrypting the off-site copies"). Plain copies still work.
  REMOTE_NAME="${REMOTE%%:*}"
  if ! rclone config show "$REMOTE_NAME" 2>/dev/null | grep -q '^type = crypt'; then
    echo "warning: $REMOTE_NAME is not an encrypted (crypt) remote: the off-site copies are readable by anyone with its keys" >&2
  fi
  rclone copy --no-traverse "$ARCHIVE" "$REMOTE/db/"
  rclone delete --min-age 30d "$REMOTE/db/" || true
  if [ -d "$DATA/files" ]; then
    # variants/ holds resized copies, made again on demand.
    rclone copy --ignore-existing --exclude 'tmp/**' --exclude 'variants/**' "$DATA/files" "$REMOTE/files"
  fi
  if [ -d "$DATA/apps" ]; then
    # Files visitors upload to live apps (apps/<app>/private/live): only
    # the owner can open them, and no database holds their bytes.
    rclone copy --ignore-existing --include '/*/private/live/**' "$DATA/apps" "$REMOTE/private"
  fi
  stamp .last-offsite
  echo "copied to $REMOTE"
fi
