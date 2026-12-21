#!/usr/bin/env bash
# Restore drill: prove the newest backup can bring the platform back.
#
# Unpacks the newest archive backup.sh made into a temporary folder, checks
# every database with SQLite's integrity_check, then has the renoxium binary
# open every live app of the copy and read its rows (renoxium restore-check:
# it starts no jobs, sends nothing and opens no port). The copy is deleted
# afterwards. On success it writes the stamp .last-restore-check in the data
# folder, so the operators can see when the drill last passed.
#
# Usage: restore-check.sh [backup-root] [binary] [data-dir]
# Run it weekly, e.g. from cron:
#   echo '40 4 * * 0 root /opt/renoxium/restore-check.sh >/var/log/renoxium-restore-check.log 2>&1' | sudo tee /etc/cron.d/renoxium-restore-check
set -euo pipefail
umask 077

ROOT="${1:-/var/backups/renoxium}"
BIN="${2:-/opt/renoxium/renoxium}"
DATA="${3:-/var/lib/renoxium}"

ARCHIVE="$(ls -1t "$ROOT"/renoxium-*.tar.gz 2>/dev/null | head -n1 || true)"
if [ -z "$ARCHIVE" ]; then
  echo "restore-check: no archive in $ROOT" >&2
  exit 1
fi
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
tar -C "$TMP" -xzf "$ARCHIVE"
COPY="$(find "$TMP" -mindepth 1 -maxdepth 1 -type d | head -n1)"

n=0
bad=0
while IFS= read -r -d '' db; do
  n=$((n + 1))
  result="$(sqlite3 "$db" 'PRAGMA integrity_check;' 2>&1 | head -n3)"
  if [ "$result" != "ok" ]; then
    echo "restore-check: damaged: ${db#"$COPY"/}: $result"
    bad=1
  fi
done < <(find "$COPY" -name '*.db' -print0)
echo "restore-check: $n databases checked in $(basename "$ARCHIVE")"
[ "$bad" = 0 ] || exit 1

"$BIN" -data "$COPY" restore-check

date -u +%s > "$DATA/.last-restore-check.tmp" && chmod 644 "$DATA/.last-restore-check.tmp" && mv "$DATA/.last-restore-check.tmp" "$DATA/.last-restore-check"
echo "restore-check: OK"
