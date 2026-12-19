# Execution plan

Source of truth: owner's architecture + master prompt (2026-12-19). Local-only build.

## Runtime confirmed 2026-12-19
- Ubuntu 24.04, 4 vCPU visible / 1.5 CPU cell, ~7.8 GiB RAM, 144 GiB free disk, filesystem persists.
- Go 1.24.0 at `~/workspace/.go-toolchain/bin/go` (not on PATH). Node v24.22.1, npm 10.9.4, git 2.43, gh 2.102 (not logged in), python3 3.12, sqlite3.
- No Docker/Podman, no local PostgreSQL, no nginx initially. Root shell available; disposable local Postgres may be installed for migration tests only.
- GitHub connector connected (OAuth+MCP); `create_repository`/`push_files` available. Repo visibility not yet confirmed by owner -> ask before creating.
- Subagents available; used for frontend, deploy/migrations, builder/docs with disjoint file ownership.

## Phases
1. Control docs + contracts (this file, task board, threat model, research log).
2. Go core: domain, store interface (memory local + pgx Postgres), auth (Supabase JWKS/HS256 + local dev adapter), projects/quotas, FIFO queue (concurrency 1), ZIP validation, local builder (local-only), publisher client, GitHub App/webhook/dispatch logic (mock-tested, never dispatched), SSE logs, notifications, admin, env vars (AES-256-GCM).
3. Publisher service: HMAC deployment tokens, safe extraction, immutable releases, atomic activation, rollback, pause/resume, retention (3), hostname map, local static serving with SPA fallback/404/503.
4. React+TS+Vite+Tailwind dashboard: overview, projects, create/import, project detail, deployments/logs, notifications, account, admin, auth (Supabase when configured, dev login locally).
5. Migrations (Goose SQL + RLS), deploy templates (nginx/systemd/cloudflare/datadog/scripts), builder workflow + helper scripts (authored, never run).
6. Tests: Go unit/integration/adversarial + e2e script (ZIP -> publish -> serve -> rollback -> pause), frontend build/typecheck, migration apply on disposable Postgres if installable.
7. Independent review, secret scan, README/runbook, local commit(s).
8. GitHub repo creation+push only after owner confirms name/visibility; no `.github/workflows/` in repo so push triggers nothing.

## Key design decisions (see DECISIONS.md)
- One Go module at repo root (`go.mod`) with `apps/api` and `services/publisher` commands and `internal/` packages. Simpler than multi-module; still two binaries.
- Store interface with in-memory (local/test, zero credentials) and pgx/Postgres (production) implementations sharing domain logic.
- Local builder executes preset commands only when `PLATFORM_ENV=local`; production mode dispatches central builder workflow and refuses local execution.
