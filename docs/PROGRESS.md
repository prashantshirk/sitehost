# SiteHost progress log

Append-only. Newest entries at the bottom. Record what was actually
done and verified, not intentions.

## 2026-12-19

- Product/repo named **SiteHost** (`sitehost`) by owner.
- Execution plan, task board, security threat model created by lead.
  Local-only boundaries set: no VM/production contact, no workflow
  execution, no deploys, no real secrets.
- Builder pipeline authored (builder agent):
  `builder/workflows/build-and-publish.yml` (dispatch-only, prepare/
  build/publish jobs, OIDC prepare+publish, credential-free build,
  5/15/5 timeouts, 1-day artifacts — deliberately outside
  `.github/workflows/`), `builder/scripts/validate-output.mjs`,
  `preset-commands.mjs`, `safe-extract.py`, `builder/README.md`.
  Verified locally: YAML parses with expected structure/permissions,
  all 6 `run:` blocks pass `bash -n`, scripts exercised against temp
  dirs (valid output, symlink/count/index rejections, preset plans,
  Angular output resolution, ZIP traversal rejection with no partial
  extraction). Workflow itself never run/dispatched.
- Docs authored: RESEARCH_LOG (confirmed vs unverified, official
  URLs), DECISIONS (ADR-1…8), RISK_REGISTER, TEST_STRATEGY, RUNBOOK,
  this log.
- Open/unverified by design: Actions billing numbers, Brevo limits,
  Datadog student entitlement, Supabase/Cloudflare behaviour on real
  accounts — owner verification steps recorded in RESEARCH_LOG.md and
  RUNBOOK.md.

- 2026-12-19 lead: Go API+publisher built; go vet clean; go test ./... pass
  (incl. ZIP e2e deploy/rollback/pause, cross-tenant, malicious ZIP, webhook
  vector, env masking). Real binaries verified: dev login -> project -> ZIP
  deploy success -> site served by publisher -> logs. Frontend (Geist+shadcn,
  Vercel-style) builds; screenshots verified login/projects/overview.
  Owner: name=sitehost, no permission asks, GitHub = only the sitehost repo.
  No VM/production/workflow/deployment touched.
- 2026-12-19 lead: independent review done; fixed C1-C4/H1-H11 + mediums
  (installation ownership+ signed install state, RLS SELECT-only, trusted
  email verification, builder OIDC fail-closed, workflow contract alignment,
  rollback/source-path persistence, queue caps, fail-closed PLATFORM_ENV,
  publisher secret split, dotfile stripping, storage accounting, multipart
  cleanup). Regression tests added. Migrations applied + store integration
  test passed on disposable embedded Postgres 16.4.
- 2026-12-19 lead: private repo github.com/prashantshirk/sitehost created
  (connector create 403, created via owner Chrome), 131-file snapshot pushed
  to main a69987089432acdcad26522cde7f1eb4cafa81ca, verified via list_commits
  + README fetch. No .github/workflows in repo; no workflow ran.
