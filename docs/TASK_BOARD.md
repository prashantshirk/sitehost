# Task board

| ID | Task | Owner | Status |
|----|------|-------|--------|
| T1 | Runtime discovery + control docs | lead | done |
| T2 | Go domain/store/auth/API/queue/ZIP/GitHub logic | lead | done |
| T3 | Publisher service + release lifecycle | lead | done |
| T4 | React dashboard (Vercel-style Geist+shadcn) | frontend agent | done |
| T5 | Migrations + RLS | deploy agent | done |
| T6 | Deploy templates (nginx/systemd/cloudflare/datadog) | deploy agent | done |
| T7 | Builder workflow + scripts (author only) | builder agent | done |
| T8 | Docs: research log, runbook, decisions, risks, test strategy | builder agent + lead | done |
| T9 | Go tests + e2e + PG migration verification | lead | done |
| T10 | Frontend build/typecheck | frontend agent + lead | done |
| T11 | Independent security/code review + fixes | reviewer agent + lead | done |
| T12 | Secret scan, README, commit | lead | done |
| T13 | GitHub repo create+push (private, sitehost only, no workflows) | lead | done a699870 |

Acceptance: see master prompt §16 definition of done. Anything not verifiable locally
(real Supabase OAuth, GitHub App install, Cloudflare, Datadog entitlement, Brevo limits)
is documented as a manual owner step, never faked.
