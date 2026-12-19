# systemd units — SiteHost

Templates only; the owner installs them manually. Nothing here is applied
by this repo.

| Unit | Runs on | Binary | Role |
|---|---|---|---|
| `sitehost-api.service` | VM2 | `/opt/sitehost/bin/sitehost-api` | Control plane: auth, projects, queue, GitHub webhooks, dashboard API |
| `sitehost-publisher.service` | VM1 | `/opt/sitehost/bin/sitehost-publisher` | Artifact intake (HMAC), immutable releases, atomic `current` symlink, nginx map generation |

Both units:

- run as the unprivileged `sitehost` user/group,
- read config/secrets **only** from `/etc/sitehost/sitehost.env`
  (create it from `.env.example`, `chown root:sitehost`, `chmod 0640`;
  never commit the real file),
- are hardened (`ProtectSystem=strict`, `PrivateTmp`, `NoNewPrivileges`,
  empty capability set, syscall filter, restricted address families),
- write only to their declared `ReadWritePaths`
  (API: `/var/lib/sitehost`; publisher: `/srv/sitehost`,
  `/var/lib/sitehost`, `/etc/nginx/sitehost` for generated maps),
- restart on failure with a 5 s delay; graceful stop via SIGTERM (30 s).

## Manual install sketch (owner)

```bash
sudo useradd --system --home /var/lib/sitehost --shell /usr/sbin/nologin sitehost
sudo mkdir -p /opt/sitehost/bin /var/lib/sitehost /etc/sitehost
# VM1 only: sudo mkdir -p /srv/sitehost/sites /etc/nginx/sitehost
sudo chown -R sitehost:sitehost /var/lib/sitehost /srv/sitehost /etc/nginx/sitehost
sudo install -m 0640 -o root -g sitehost sitehost.env /etc/sitehost/sitehost.env
sudo cp deploy/systemd/sitehost-*.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now sitehost-api        # on VM2
sudo systemctl enable --now sitehost-publisher  # on VM1
journalctl -u sitehost-api -f
```

The publisher additionally needs a narrowly-scoped sudoers entry to test
and reload nginx after regenerating the hostname map, e.g.:

```
sitehost ALL=(root) NOPASSWD: /usr/sbin/nginx -t, /bin/systemctl reload nginx
```

Verify the exact binary paths on the VM (`command -v nginx systemctl`)
before writing that rule, and grant nothing broader.
