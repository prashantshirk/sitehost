# SiteHost

A small self-hosted static frontend hosting platform inspired by Vercel/Netlify.
Users register, create projects, deploy by ZIP upload or GitHub repository, and
get a live URL like `portfolio.yourdomain.com` — with deployment history, live
logs, rollback, pause/resume, quotas and an admin dashboard.

Built local-first: everything in this repo runs and is tested locally.
Production deployment (two Ubuntu VMs, Supabase, Cloudflare, GitHub Actions
builder) is prepared as code/templates and applied manually by the owner.
See `docs/RUNBOOK.md`.

## Architecture

```
Users ── Cloudflare DNS/Tunnel ──┬── app.<domain>  ── VM2 control plane (Go API + React dashboard)
                                 └── *.<domain>    ── VM1 static host (nginx + Go publisher)
Supabase: Auth (email/Google/GitHub) + PostgreSQL metadata (RLS)
GitHub App: selected-repo access ── central private builder repo (Actions) builds
VM1 local disk: immutable releases, atomic `current` symlink, 3-release retention
```

- Dashboard: React + TypeScript + Vite + Tailwind v4 + shadcn/ui + Geist (Vercel-style)
- API: Go + Chi, pgx/Postgres in production, in-memory store for local dev
- Publisher: small Go service, HMAC deployment tokens, safe ZIP extraction
- Queue: PostgreSQL-backed global FIFO, concurrency 1
- Builds: GitHub-hosted runners only in production — never on VM1/VM2.
  A local builder adapter (gated to `PLATFORM_ENV=local`) exists for development.
- No Kubernetes/Redis/Kafka/R2/SSR/functions/custom domains/teams/billing.

## Quick start (local, no credentials needed)

Prerequisites: Go 1.24+, Node 20+ (22 recommended).

```bash
./scripts/dev.sh        # builds + starts publisher :8090, API :8080, dashboard :5173
```

Open http://localhost:5173, sign in with any email (local dev login), create a
project, upload a ZIP containing `index.html` (try `examples/plain-site` zipped),
and open `http://<slug>.localhost:8090`.

Stop with Ctrl-C. Local data lives in `./data/` (gitignored).

## Commands

```bash
./scripts/dev.sh        # run everything locally
./scripts/test.sh       # Go tests + vet + frontend typecheck/build + builder script checks
make build              # build Go binaries + dashboard
docker compose up -d    # optional: local Postgres 16 for migration testing
```

## Repository layout

```
apps/web/            React dashboard (shadcn/ui, Geist)
apps/api/            Go control plane entrypoint
services/publisher/  Go publisher entrypoint
internal/            domain, store (memory+pgx), auth (Supabase JWKS), api, publisher, ziputil, githubapp
database/migrations/ Goose SQL migrations + RLS policies
builder/             central builder workflow (source artifact, NOT .github/workflows) + scripts
deploy/              nginx, systemd, Cloudflare, Datadog templates + manual install scripts
docs/                execution plan, threat model, decisions, risks, research log, runbook
examples/plain-site/ sample site to ZIP and deploy
```

## Limits (enforced in API + publisher)

ZIP 25 MB compressed / 100 MB extracted / 2,000 files · build 15 min ·
publish 5 min · 1 concurrent deployment (FIFO) · 5 projects/account ·
100 MB/project · 500 MB/account · 3 releases + 10 logs retained per project.

## Production setup (manual, owner-run)

Follow `docs/RUNBOOK.md` in order: Supabase project + migrations + Auth
providers + Brevo SMTP + Turnstile → GitHub App → private builder repo
(copy `builder/workflows/build-and-publish.yml`) → VM1/VM2 install scripts →
Cloudflare DNS/Tunnel (including the dedicated `publish.<domain>`
tunnel hostname to the VM1 publisher, HMAC-token authenticated) → Datadog
(verify student entitlement first). Organization GitHub App installations
are claimed via OAuth (`GITHUB_APP_CLIENT_ID`/`SECRET`, endpoint
`POST /api/github/installations/oauth`); personal installations bind to
the caller's verified GitHub identity.

Cost target is ₹0/month on existing Azure student resources + free tiers,
conditional on credits/entitlements; the domain renewal still costs money.
Free-tier limits change — verify in each account before relying on them
(`docs/RESEARCH_LOG.md` marks what is confirmed vs unverified).

## Security notes

Ownership checked on every API operation (RLS as second layer) · Supabase JWTs
verified via JWKS (RS256/ES256) · ZIP extraction rejects traversal/symlinks/
duplicates/bombs · hostname→project mapping is explicit, never Host-derived ·
build jobs get no publish credentials; publish tokens are deployment-scoped and
short-lived · env vars encrypted AES-256-GCM (values are public once bundled —
never put real secrets in frontend env vars).
