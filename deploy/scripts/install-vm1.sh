#!/usr/bin/env bash
# =====================================================================
# SiteHost VM1 install (nginx + publisher). OWNER RUNS THIS MANUALLY.
#
# This script is a template authored in the repo. It is NOT run by CI,
# by agents, or by any automation. Review every line before running.
#
# DRY-RUN BY DEFAULT: without SITEHOST_INSTALL_CONFIRM=yes it only echoes
# the commands it would run. To actually install (on VM1, as root/sudo):
#   sudo SITEHOST_INSTALL_CONFIRM=yes ./install-vm1.sh
#
# Prerequisites (manual, before this script):
#   - Ubuntu 24.04 VM, DNS/Cloudflare Tunnel planned (deploy/cloudflare/)
#   - sitehost-publisher binary built and copied to ./bin/sitehost-publisher
#   - /etc/platform/platform.env prepared from .env.vm1.example (MINIMAL secrets — never the VM2 file) (real values,
#     root:sitehost 0640) — this script never creates secrets.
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
echo "SiteHost VM1 install — repo: $REPO_DIR — dry_run=$DRY_RUN"

# Packages
run apt-get update
run apt-get install -y nginx

# Service user + directories
run useradd --system --home /var/lib/sitehost --shell /usr/sbin/nologin sitehost || true
run usermod -aG sitehost www-data || true
run mkdir -p /opt/sitehost/bin /var/lib/sitehost /etc/platform \
             /srv/sitehost/sites /etc/nginx/sitehost /usr/share/sitehost/pages
run chown -R sitehost:sitehost /var/lib/sitehost /srv/sitehost /etc/nginx/sitehost
run chmod 750 /srv/sitehost /var/lib/sitehost

# Binary (owner copies the built artifact next to the repo first)
run install -m 0755 -o root -g root "$REPO_DIR/bin/sitehost-publisher" /opt/sitehost/bin/sitehost-publisher

# nginx: tenant serving config + branded pages + empty generated maps.
# NOTE: edit server_name in platform.conf to the real wildcard domain first.
run install -m 0644 "$REPO_DIR/deploy/nginx/platform.conf" /etc/nginx/sites-available/sitehost
run install -m 0644 "$REPO_DIR/deploy/nginx/pages/404.html" /usr/share/sitehost/pages/404.html
run install -m 0644 "$REPO_DIR/deploy/nginx/pages/503.html" /usr/share/sitehost/pages/503.html
run touch /etc/nginx/sitehost/sites.map /etc/nginx/sitehost/spa.map
run chown sitehost:sitehost /etc/nginx/sitehost/sites.map /etc/nginx/sitehost/spa.map
run ln -sfn /etc/nginx/sites-available/sitehost /etc/nginx/sites-enabled/sitehost

# Publisher may test+reload nginx after map regeneration — nothing broader.
# Verify paths with: command -v nginx systemctl
echo '[manual] add sudoers rule: sitehost ALL=(root) NOPASSWD: /usr/sbin/nginx -t, /bin/systemctl reload nginx'

# systemd unit (EnvironmentFile=/etc/platform/platform.env must already exist)
run install -m 0644 "$REPO_DIR/deploy/systemd/sitehost-publisher.service" /etc/systemd/system/sitehost-publisher.service
run nginx -t
run systemctl daemon-reload
run systemctl enable --now nginx sitehost-publisher

echo "Done (dry_run=$DRY_RUN). Next manual steps: Cloudflare Tunnel for the"
echo "wildcard hostname (deploy/cloudflare/README.md), firewall 80/443 to"
echo "tunnel-only, verify with: systemctl status sitehost-publisher nginx"
