# Cloudflare setup — SiteHost (MANUAL OWNER STEPS)

> **Nothing in this repo touches Cloudflare.** No API tokens, no Terraform,
> no scripts. Every step below is done by the owner, by hand, in the
> Cloudflare dashboard, when (and only when) they decide to deploy.
> Replace `example.com` with the real domain throughout.

## Topology

```
app.example.com      ──► Cloudflare Tunnel ──► VM2 (sitehost-api + dashboard)
*.example.com        ──► Cloudflare Tunnel ──► VM1 (nginx tenant sites)
publish.example.com  ──► Cloudflare Tunnel ──► VM1 publisher :8090 (HMAC only)
```

- `app.example.com` — dashboard + API (control plane, VM2).
- `<slug>.example.com` — flat first-level project subdomains (Universal SSL
  covers this level), served by nginx on VM1 via the explicit hostname map.
  Reserved slugs (`app`, `publish`, `api`, `www`, `admin`, …) are rejected
  by the API so tenants cannot claim platform hostnames.
- `publish.example.com` — the ONLY route to the publisher. The API (VM2)
  and the GitHub builder reach it at `PUBLISHER_URL=https://publish.example.com`;
  every request needs a short-lived deployment-scoped HMAC token. Never
  expose the publisher port directly.

## 1. DNS

1. Add the domain to Cloudflare and switch nameservers at the registrar.
2. DNS records are created automatically when you add Tunnel public
   hostnames (step 2). You should end up with proxied CNAMEs:
   - `app` → `<tunnel-id>.cfargotunnel.com`
   - `*` → `<tunnel-id>.cfargotunnel.com`
   - `publish` → `<tunnel-id>.cfargotunnel.com`
3. Do **not** create A/AAAA records pointing at the VM public IPs; the
   tunnel is the only ingress. Firewall the VMs so 80/443 are not publicly
   reachable (SSH via Tailscale/allowlist only).

## 2. Cloudflare Tunnel (one tunnel per VM, or one tunnel, two connectors)

1. Zero Trust dashboard → Networks → Tunnels → create tunnel
   `sitehost-vm2`, install `cloudflared` on VM2 with the token shown
   (owner pastes it on the VM; never commit it).
2. Add public hostname: `app.example.com` → `http://localhost:<API_PORT>`
   (the port `sitehost-api` listens on; dashboard static files are served
   by the API or a local static server on VM2).
3. Repeat on VM1 with tunnel `sitehost-vm1` and public hostnames
   `*.example.com` → `http://localhost:80` (nginx) and
   `publish.example.com` → `http://localhost:8090` (publisher).
   Wildcard public hostnames are supported for tunnels; verify in the
   dashboard at setup time, as plan limits change.
4. Keep `cloudflared` updated; run it as a systemd service
   (`cloudflared service install`).

## 3. TLS / Universal SSL limits — read this

- Universal SSL (free) covers the apex and **one level** of subdomain:
  `example.com` and `*.example.com`. It does **not** cover
  `*.example.com` (that's a second level: `slug.example.com`).
- Options, in order of preference:
  1. **Flatten the tenant domain**: serve projects at `<slug>.example.com`
     using the wildcard `*.example.com` (covered by Universal SSL), and
     put the dashboard at `app.example.com`. Reserve slugs like `app`,
     `api`, `www`, `admin` in the API so tenants can't claim them.
     Update `deploy/nginx/platform.conf` `server_name` accordingly.
  2. **Advanced Certificate Manager** (paid add-on) for a
     `*.example.com` certificate — only if the owner explicitly
     accepts the cost.
  3. Origin certificates + DNS-only records — loses tunnel-only ingress;
     not recommended.
- Set SSL/TLS mode to **Full (strict)** if the origin ever presents a
  cert; with tunnel-to-localhost HTTP, edge TLS is what browsers see.
- Enable "Always Use HTTPS" and HSTS (start with a short max-age; only
  preload after everything is verified).

## 4. Turnstile (dashboard auth forms)

1. Dashboard → Turnstile → Add site: name `sitehost-app`, domain
   `app.example.com`, widget mode **Managed**.
2. Put the **site key** in the dashboard build config
   (`VITE_TURNSTILE_SITE_KEY`). The dashboard shows the widget on the
   registration form only and passes the token to Supabase signUp.
3. Put the **secret key** in Supabase Auth → CAPTCHA protection settings;
   Supabase verifies registration tokens server-side. The Go API never
   sees Turnstile tokens.

## 5. Cache rules

Tenant HTML must never be cached at the edge (deploys/rollbacks are
instant); fingerprinted assets should be.

1. Caching → Cache Rules → create:
   - **Assets**: hostname matches `*.example.com` (or the flattened
     wildcard) AND URI path starts with `/assets/` → Eligible for cache,
     Edge TTL: respect origin (nginx sends `immutable, max-age=31536000`).
   - **HTML bypass**: hostname matches tenant wildcard AND
     (path ends with `.html` OR path is `/` OR no file extension) →
     Bypass cache.
   - **App/API bypass**: hostname equals `app.example.com` → Bypass cache
     (dashboard HTML + all API responses).
2. Leave "Cache Level" standard; do not enable "Cache Everything" globally.
3. Purge is not part of the deploy flow: immutable assets + uncached HTML
   make purges unnecessary. If a tenant ships non-fingerprinted assets
   they follow the origin `Cache-Control` nginx sends.

## 6. Hardening checklist (manual, verify each)

- [ ] WAF managed rules on (free tier ruleset), Bot Fight Mode considered
      (can break API clients — test webhooks after enabling).
- [ ] Rate-limit rule on `app.example.com` auth endpoints.
- [ ] GitHub webhook path excluded from bot challenges (GitHub cannot
      solve them); the API verifies `X-Hub-Signature-256` instead.
- [ ] Origin IPs not in DNS; VM firewalls deny public 80/443.
- [ ] Tunnel tokens stored only on their VM, rotated if leaked.
