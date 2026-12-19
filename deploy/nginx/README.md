# nginx — SiteHost tenant serving (VM1)

Template only. The owner installs this manually on VM1; nothing in this
repo connects to or configures a server.

## Files

| File | Installs to | Purpose |
|---|---|---|
| `platform.conf` | `/etc/nginx/sites-available/sitehost` (symlink into `sites-enabled/`) | Hostname map + tenant server block |
| `sites.map.example` | `/etc/nginx/sitehost/sites.map` (publisher-generated) | Explicit hostname → slug allowlist |
| `spa.map.example` | `/etc/nginx/sitehost/spa.map` (publisher-generated) | Slug → SPA fallback on/off |
| `pages/404.html`, `pages/503.html` | `/usr/share/sitehost/pages/` | Branded platform error pages |

Replace `sites.example.com` in `platform.conf` with the real wildcard
domain before installing.

## How routing works (and why)

1. `map $host $project_slug` looks the request hostname up in
   `sites.map`. **The path is never derived from the Host header** — only
   hostnames the publisher explicitly wrote into the map resolve to a slug.
   Unknown hosts get an empty slug and hit the `default_server` 404.
2. Files are served from `/srv/sitehost/sites/<slug>/current`, where
   `current` is an atomic symlink to an immutable release directory owned
   by the publisher. A failed deploy never moves the symlink.
3. If `/srv/sitehost/sites/<slug>/paused` exists, every request (including
   `/assets/`) returns the branded 503 page.
4. `/assets/` gets `Cache-Control: public, max-age=31536000, immutable`
   (fingerprinted build output); HTML gets `no-cache` so deploys and
   rollbacks take effect immediately.
5. Unknown paths: tenant `404.html` if shipped, else `/index.html` when
   the project's SPA fallback is on, else the platform 404 page.
6. Dotfiles (`.env`, `.git`, …) are never served; gzip and baseline
   security headers are on. No platform CSP — tenant sites run their own
   scripts.

## Map generation contract (publisher)

- Regenerate **both** maps from the database on project create/rename/
  delete and on SPA-fallback toggle.
- Validate every slug against `^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$` before
  writing; refuse the whole write if any slug fails.
- Write to a temp file in the same directory, `fsync`, `rename()` over the
  live map (atomic), then `nginx -t`. Only reload (`nginx -s reload` or
  `systemctl reload nginx`) if the test passes; on failure restore the
  previous map and alert — never reload a broken config.
- The publisher user needs write access to `/etc/nginx/sitehost/` and a
  narrowly-scoped sudoers rule for `nginx -t` + reload, nothing more.

## Manual install sketch (owner, on VM1)

```bash
sudo mkdir -p /etc/nginx/sitehost /usr/share/sitehost/pages /srv/sitehost/sites
sudo cp deploy/nginx/platform.conf /etc/nginx/sites-available/sitehost
sudo cp deploy/nginx/pages/*.html /usr/share/sitehost/pages/
sudo touch /etc/nginx/sitehost/sites.map /etc/nginx/sitehost/spa.map
sudo ln -s /etc/nginx/sites-available/sitehost /etc/nginx/sites-enabled/sitehost
sudo nginx -t && sudo systemctl reload nginx
```

TLS is terminated at Cloudflare (Tunnel); this origin listens on plain
HTTP and must not be publicly reachable except through the tunnel —
see `deploy/cloudflare/README.md`.
