#!/usr/bin/env bash
# Runs every 5 minutes (renoxium-live-backup.timer), next to Litestream.
#
# 1. Copies uploaded images and visitors' private uploads from the last hour
#    to the off-site remote of backup.sh (RENOXIUM_BACKUP_REMOTE), so a lost
#    server loses minutes of uploads instead of a day. Stored files never
#    change, so only new ones are sent; backup.sh still copies all of them
#    once a day in case one was missed.
# 2. Writes the stamp .last-replica in the data folder when Litestream is
#    running and the copy worked. The server's monitor alerts the operators
#    when the stamp is more than 15 minutes old.
#
# Usage: live-backup.sh [data-dir]
set -euo pipefail
umask 077

DATA="${1:-/var/lib/renoxium}"
ENV_FILE="${RENOXIUM_ENV_FILE:-/etc/renoxium/env}"
if [ -z "${RENOXIUM_BACKUP_REMOTE:-}" ] && [ -r "$ENV_FILE" ]; then
  RENOXIUM_BACKUP_REMOTE="$(sed -n 's/^RENOXIUM_BACKUP_REMOTE=//p' "$ENV_FILE" | tail -n1)"
fi

if ! systemctl is-active --quiet renoxium-litestream; then
  echo "live-backup: renoxium-litestream is not running: sudo systemctl status renoxium-litestream" >&2
  exit 1
fi

if [ -n "${RENOXIUM_BACKUP_REMOTE:-}" ]; then
  REMOTE="${RENOXIUM_BACKUP_REMOTE%/}"
  # --max-age keeps each run small: only files written in the last hour are
  # compared with the remote, however many images the server holds.
  if [ -d "$DATA/files" ]; then
    rclone copy --max-age 1h --no-traverse --ignore-existing --exclude 'tmp/**' --exclude 'variants/**' "$DATA/files" "$REMOTE/files"
  fi
  if [ -d "$DATA/apps" ]; then
    rclone copy --max-age 1h --no-traverse --ignore-existing --include '/*/private/live/**' "$DATA/apps" "$REMOTE/private"
  fi
fi

date -u +%s > "$DATA/.last-replica.tmp" && chmod 644 "$DATA/.last-replica.tmp" && mv "$DATA/.last-replica.tmp" "$DATA/.last-replica"
