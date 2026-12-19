#!/usr/bin/env bash
# =====================================================================
# SiteHost metadata backup (pg_dump of the platform database).
# OWNER RUNS THIS MANUALLY (or from the owner's own cron on VM2).
#
# Not run by CI/agents/automation. Tenant site files live on VM1 under
# /srv/sitehost/sites and are NOT covered here — back those up separately.
#
# DRY-RUN BY DEFAULT: without SITEHOST_BACKUP_CONFIRM=yes it only echoes
# what it would do. Real run:
#   SITEHOST_BACKUP_CONFIRM=yes DATABASE_URL=postgres://... ./backup-metadata.sh
#
# DATABASE_URL is read from the environment only; never hard-code it here
# and never commit a dump (dumps contain user emails + env-var ciphertext).
# =====================================================================
set -euo pipefail

DRY_RUN=1
if [[ "${SITEHOST_BACKUP_CONFIRM:-}" == "yes" ]]; then
  DRY_RUN=0
fi

BACKUP_DIR="${SITEHOST_BACKUP_DIR:-/var/backups/sitehost}"
RETENTION_DAYS="${SITEHOST_BACKUP_RETENTION_DAYS:-14}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="$BACKUP_DIR/sitehost-metadata-$STAMP.sql.gz"

echo "SiteHost metadata backup — dry_run=$DRY_RUN — target: $OUT_FILE"

if [[ "$DRY_RUN" == "1" ]]; then
  echo "[dry-run] mkdir -p $BACKUP_DIR && chmod 700 $BACKUP_DIR"
  echo "[dry-run] pg_dump \"\$DATABASE_URL\" --no-owner --no-privileges | gzip > $OUT_FILE.tmp && mv $OUT_FILE.tmp $OUT_FILE"
  echo "[dry-run] find $BACKUP_DIR -name 'sitehost-metadata-*.sql.gz' -mtime +$RETENTION_DAYS -delete"
  echo "Set SITEHOST_BACKUP_CONFIRM=yes (and DATABASE_URL) for a real run."
  exit 0
fi

: "${DATABASE_URL:?DATABASE_URL must be set in the environment}"
command -v pg_dump >/dev/null || { echo "ERROR: pg_dump not found" >&2; exit 1; }

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

# Write to a temp file first so a failed dump never leaves a truncated
# file that looks like a valid backup.
pg_dump "$DATABASE_URL" --no-owner --no-privileges | gzip > "$OUT_FILE.tmp"
mv "$OUT_FILE.tmp" "$OUT_FILE"
chmod 600 "$OUT_FILE"
echo "Wrote $OUT_FILE ($(du -h "$OUT_FILE" | cut -f1))"

# Retention: delete dumps older than RETENTION_DAYS.
find "$BACKUP_DIR" -name 'sitehost-metadata-*.sql.gz' -type f \
  -mtime +"$RETENTION_DAYS" -print -delete

echo "Reminder: copy backups off-VM (owner's storage) and test a restore"
echo "into a disposable local Postgres before relying on them."
