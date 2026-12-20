#!/usr/bin/env bash
# Backup SiteHost release storage + metadata. Owner-run template.
# Usage: PUBLISHER_ROOT=/srv/sitehost BACKUP_DIR=/var/backups/sitehost ./backup.sh
set -euo pipefail
PUBLISHER_ROOT="${PUBLISHER_ROOT:-/srv/sitehost}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/sitehost}"
umask 077
mkdir -p "$BACKUP_DIR"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
items=(sites)
[ -f "$PUBLISHER_ROOT/bandwidth.json" ] && items+=(bandwidth.json)
tar -czf "$BACKUP_DIR/releases-$stamp.tar.gz" -C "$PUBLISHER_ROOT" "${items[@]}"
echo "wrote $BACKUP_DIR/releases-$stamp.tar.gz"
if [ -n "${DATABASE_URL:-}" ] && command -v pg_dump >/dev/null; then
  # Split DATABASE_URL into PG* env so the password never appears in argv.
  eval "$(python3 - <<'PY'
import os, shlex, urllib.parse
u = urllib.parse.urlparse(os.environ["DATABASE_URL"])
for k, v in [("PGHOST", u.hostname or ""), ("PGPORT", str(u.port or 5432)),
             ("PGUSER", urllib.parse.unquote(u.username or "")),
             ("PGPASSWORD", urllib.parse.unquote(u.password or "")),
             ("PGDATABASE", u.path.lstrip("/"))]:
    print(f"export {k}={shlex.quote(v)}")
PY
)"
  tmp="$BACKUP_DIR/metadata-$stamp.sql.tmp"
  if pg_dump > "$tmp"; then
    mv "$tmp" "$BACKUP_DIR/metadata-$stamp.sql"
    echo "wrote $BACKUP_DIR/metadata-$stamp.sql"
  else
    rm -f "$tmp"
    echo "pg_dump failed; releases backup kept" >&2
  fi
fi
ls -1t "$BACKUP_DIR"/releases-*.tar.gz 2>/dev/null | tail -n +8 | xargs -r rm --
ls -1t "$BACKUP_DIR"/metadata-*.sql 2>/dev/null | tail -n +8 | xargs -r rm --
