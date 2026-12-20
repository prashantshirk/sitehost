#!/usr/bin/env bash
# =====================================================================
# SiteHost VM2 install (API + dashboard). OWNER RUNS THIS MANUALLY.
#
# This script is a template authored in the repo. It is NOT run by CI,
# by agents, or by any automation. Review every line before running.
#
# DRY-RUN BY DEFAULT: without SITEHOST_INSTALL_CONFIRM=yes it only echoes
# the commands it would run. To actually install (on VM2, as root/sudo):
#   sudo SITEHOST_INSTALL_CONFIRM=yes ./install-vm2.sh
#
# Prerequisites (manual, before this script):
#   - Ubuntu 24.04 VM, Cloudflare Tunnel planned (deploy/cloudflare/)
#   - sitehost-api binary built and copied to ./bin/sitehost-api
#   - dashboard build copied to ./bin/dashboard/ (static files)
#   - /etc/platform/platform.env prepared from .env.vm2.example (real values,
#     root:sitehost 0640) — this script never creates secrets.
#   - Supabase project created and migrations applied by the owner
#     (database/README.md) — this script never touches the database.
# =====================================================================
set -euo pipefail

DRY_RUN=1
if [[ "${SITEHOST_INSTALL_CONFIRM:-}" == "yes" ]]; then
  DRY_RUN=0
fi

run() {
  if [[ "$DRY_RUN" == "1" ]]; then
    printf '[dry-run] %s\n' "$*"
  else
    printf '[run] %s\n' "$*"
    "$@"
  fi
}

if [[ "$DRY_RUN" == "0" && "$(id -u)" != "0" ]]; then
  echo "ERROR: run as root (sudo) when SITEHOST_INSTALL_CONFIRM=yes" >&2
  exit 1
fi

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
echo "SiteHost VM2 install — repo: $REPO_DIR — dry_run=$DRY_RUN"

run apt-get update
run apt-get install -y ca-certificates curl

# Service user + directories
run useradd --system --home /var/lib/sitehost --shell /usr/sbin/nologin sitehost || true
run mkdir -p /opt/sitehost/bin /opt/sitehost/dashboard /var/lib/sitehost /etc/platform
run chown -R sitehost:sitehost /var/lib/sitehost
run chmod 750 /var/lib/sitehost

# Binaries / dashboard (owner copies built artifacts next to the repo first)
run install -m 0755 -o root -g root "$REPO_DIR/bin/sitehost-api" /opt/sitehost/bin/sitehost-api
echo '[manual] copy dashboard build: rsync -a --delete bin/dashboard/ /opt/sitehost/dashboard/'

# systemd unit (EnvironmentFile=/etc/platform/platform.env must already exist)
run install -m 0644 "$REPO_DIR/deploy/systemd/sitehost-api.service" /etc/systemd/system/sitehost-api.service
run systemctl daemon-reload
run systemctl enable --now sitehost-api

echo "Done (dry_run=$DRY_RUN). Next manual steps: Cloudflare Tunnel for"
echo "app.<domain> -> localhost API port (deploy/cloudflare/README.md),"
echo "firewall so only the tunnel reaches the API, verify with:"
echo "  systemctl status sitehost-api && journalctl -u sitehost-api -n 50"
