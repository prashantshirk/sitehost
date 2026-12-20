#!/usr/bin/env bash
# Restore release storage from a backup.sh tarball. Owner-run template.
# Usage: PUBLISHER_ROOT=/srv/sitehost ./restore.sh /var/backups/sitehost/releases-<stamp>.tar.gz
set -euo pipefail
PUBLISHER_ROOT="${PUBLISHER_ROOT:-/srv/sitehost}"
archive="${1:?usage: restore.sh <releases-*.tar.gz>}"
# Reject traversal/absolute entries before extracting anything.
if tar -tzf "$archive" | grep -Eq '(^/|(^|/)\.\.(/|$))'; then
  echo "refusing archive with absolute or .. paths" >&2
  exit 1
fi
mkdir -p "$PUBLISHER_ROOT"
tar -xzf "$archive" --no-same-owner --no-same-permissions -C "$PUBLISHER_ROOT"
echo "restored $archive into $PUBLISHER_ROOT"
echo "next: restart publisher (regenerates nginx maps), verify a site, restore metadata SQL if needed"
