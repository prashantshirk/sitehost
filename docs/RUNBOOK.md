# SiteHost runbook

Local development first; production sections are **manual owner
procedures for later** — nothing here has been executed against real
VMs/accounts from this workspace.

## Local development

Prereqs: Go 1.24, Node 20/22, git. No Docker/Postgres/Supabase needed
for the default local mode (in-memory store, dev login, local builder).

```bash
# from repo root; PLATFORM_ENV=local enables dev auth + local builder.
# NEVER set PLATFORM_ENV=local on a production host (ADR-3).
PLATFORM_ENV=local go run ./apps/api          # API + queue
PLATFORM_ENV=local go run ./services/publisher # publisher + static serving
cd apps/web && npm install && npm run dev      # dashboard
go test ./...                                  # unit/integration tests
node builder/scripts/validate-output.mjs <dir> # builder script checks
```

Local data is disposable (in-memory store, local release dir). If a
local deploy misbehaves, check in order: API logs (deployment state),
queue (one build at a time — later deploys wait), builder output,
publisher logs, hostname map file, `current` symlink target.

## Manual production setup order (owner, later)

Do in this order; each step verified before the next. Templates live in
`deploy/`; builder steps in `builder/README.md`.

1. **Accounts/domains:** domain on Cloudflare; Supabase project
   (record JWT alg/JWKS, enable email verification); GitHub App(s);
   Brevo + Turnstile keys if enabling those features. Verify every
   "unverified" item in RESEARCH_LOG.md against the real dashboards.
2. **VM1 (serving):** nginx + publisher + cloudflared; release tree and
   hostname map dirs with correct ownership/permissions; NTP on.
3. **VM2 (control plane):** API + queue; secrets via env files
   (`/etc/platform/platform.env`, root:sitehost `0640`) (Supabase keys, GitHub App private key, webhook
   secret, publisher HMAC key, env-var encryption key); NTP on.
   `PLATFORM_ENV` must be production (local builder refuses to start).
4. **Database:** apply migrations + RLS to Supabase Postgres; run
   pgx store tests against it (or a staging project) before real users.
5. **Cloudflare:** wildcard DNS → tunnel → VM1; confirm Universal SSL
   covers `<slug>.<domain>`; API/dashboard hostnames → VM2; dedicated
   `publish.<domain>` tunnel hostname → VM1 publisher (the only publisher
   route; HMAC-token authenticated, slug `publish` is reserved).
6. **Builder:** private `sitehost-builder` repo per builder/README.md
   checklist (copy workflow+scripts — actions already SHA-pinned — set
   `PLATFORM_API_URL` variable, branch protection, spending limit).
7. **GitHub installations:** personal installations bind to the caller's
   verified GitHub identity; organization installations are claimed via
   OAuth (`GITHUB_APP_CLIENT_ID`/`GITHUB_APP_CLIENT_SECRET` on VM2,
   `POST /api/github/installations/oauth`).
8. **OIDC trust:** configure API claim checks (repo + workflow_ref +
   audience); dispatch one test deployment of your own plain site;
   confirm logs contain no tokens and the site serves over HTTPS.
9. **Backups/alerts:** back up VM1 release tree + hostname map and VM2
   config/secrets (offline copy of encryption/HMAC keys); disk, uptime,
   and Actions-spend alerts. Restore drill before public launch.

## Upgrade: preview deployments

In this order, verifying each step before the next:

1. Database: apply migration `00010_profile_avatar.sql` if it is not
   applied, then `00011_preview_deployments.sql`.
2. VM1 nginx: install the updated `deploy/nginx/platform.conf` (keep your
   domain edits), run `nginx -t`, then reload. If `nginx -t` reports a
   duplicate `map_hash_bucket_size`, `nginx.conf` already sets it: keep one
   definition of at least 256.
3. VM1: replace the publisher binary and restart it.
4. VM2: deploy the new API image.

The old publisher rejects preview slugs, so do not deploy the API first.

Rolling back the API: the old image ignores `deployments.environment` and
would publish a queued preview to production. First turn off previews on
every project, cancel queued and building previews, and delete the
`<slug>--<hash>` site directories on VM1.

## Incidents

### VM2 down — sites stay up
Expected behaviour: published sites keep serving from VM1; dashboard,
logins, new deploys, rollbacks, and webhooks are unavailable. Do not
"fix" by pointing serving at VM2. Restore VM2 (systemd service, env
files, DB connectivity), then check the queue: deployments stuck in
queued/building past their timeout are marked failed by the stale-job recovery;
users redeploy. Verify a fresh test deployment end-to-end.

### Failed deployment
Active release is never replaced on failure — confirm the site still
serves the previous release, then read the deployment log (prepare /
build / publish stage). Common causes: missing lockfile + install
failure, build script error, output validation (no `index.html`,
>2000 files, >100 MiB, symlinks), root_dir wrong, Angular multi-project
output. Fix is user-side (source/preset/root_dir) or platform-side
(builder/API bug) — never hand-edit a release dir; redeploy instead.

### Stuck queue
Symptoms: deployments queued/building far beyond 5+15+5 min builder
budget. Check: is a builder run actually active in the builder repo?
Did prepare/build fail without the failure callback (publish job
reports best-effort)? Is the API stale-job recovery running? Actions: cancel a
hung builder run in GitHub (owner action), let the stale-job recovery fail the
deployment, confirm the queue advances to the next deployment. Never
run two builds concurrently to "catch up" — concurrency 1 is a cost
and safety control.

### Disk full (VM1)
Sites may fail to publish (temp space) before serving is affected.
Check usage by project/release; retention keeps 3 releases and never
deletes the active one — verify before manual cleanup. Safe cleanup:
old non-active releases beyond retention, stale temp dirs, logs.
Then find the cause (quota bypass? runaway project?) and check quota
enforcement in API + publisher. Alert threshold should fire well
before 100%.

### Key rotation
- **GitHub App private key:** generate new key in App settings, deploy
  to VM2, verify a dispatch + installation-token mint, delete old key.
- **Webhook secret:** update in App settings and VM2 together; expect
  deliveries during the gap to fail validation and be redelivered.
- **Publisher HMAC key:** deploy new key to API + publisher together;
  in-flight deployment tokens invalidate — affected deploys fail and
  are retried. No site downtime.
- **Env-var encryption key:** requires re-encrypting stored vars
  (decrypt old → encrypt new) in a maintenance window; keep the old
  key until migration verifies. Loss of this key = users re-enter vars.
- **Supabase keys/JWT:** follow Supabase signing-key rotation; API
  follows JWKS `kid` automatically if implemented per ADR/research log.
- After any rotation: test deployment, check logs for auth failures,
  record date + reason in PROGRESS.md (never the key material).

### Suspected abuse / malicious site
Pause the project (serves 503, release preserved), preserve deployment
logs/source metadata for review, then decide: unpause, delete project,
or disable account. Builder-side abuse (mining) is bounded by timeouts
+ concurrency 1; check Actions usage for the period.
