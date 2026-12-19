# SiteHost test strategy

Principle: everything verifiable locally is verified locally; anything
needing a real account (Supabase OAuth, GitHub App install, Cloudflare,
Brevo, Datadog) is a documented manual owner step — never faked, never
mocked into a "pass" claim.

## Layers

### 1. Unit tests (Go, `go test ./...`)
- Domain: slug validation, quota accounting, deployment state machine
  (illegal transitions rejected), FIFO queue ordering/concurrency 1.
- Auth: JWKS verification with locally generated ES256/RS256 keys
  (valid, expired, wrong iss/aud, unknown kid, alg confusion HS256 vs
  RS256), legacy HS256 only when configured, dev tokens rejected
  unless `PLATFORM_ENV=local`.
- ZIP validation: traversal (`../`, absolute, Windows drive, backslash),
  symlinks/hardlinks, duplicates, count/size/depth caps, bomb
  (small compressed → large extracted), missing index.html.
- GitHub: webhook HMAC against the official test vector
  (`It's a Secret to Everybody` / `Hello, World!` →
  `sha256=757107ea…3e17`), delivery dedupe, branch/repo mismatch
  ignored; dispatch payload construction (mock HTTP, **never** a real
  dispatch); installation-token request scoping (mock).
- Builder OIDC: forged signature, wrong audience, wrong repository,
  wrong workflow_ref, expired — all rejected; correct claims accepted
  with a locally generated keypair + stub JWKS.
- Publisher tokens: HMAC bind deployment+slug+hash+expiry; replay,
  slug mismatch, hash mismatch, expired — rejected.
- Env vars: AES-256-GCM round-trip, tamper detection, masking,
  public/private split (private vars never reach builder payloads).
- Log redaction: known secret values and token-shaped strings scrubbed.

### 2. Builder scripts (Node/Python, local)
- `validate-output.mjs`: ok dir, symlink file/dir, >2000 files,
  >100 MiB, missing index.html, special files. (Exercised 2026-12-19
  against temp dirs; keep as repeatable checks.)
- `preset-commands.mjs`: every preset × package manager, frozen vs
  non-frozen lockfile, Angular `dist/*/browser` zero/one/many matches,
  unknown preset/manager exit codes.
- `safe-extract.py`: good zip/tar.gz, traversal, symlink, duplicate,
  `--strip-components` (GitHub tarball shape), no partial extraction
  on invalid archive.
- Workflow YAML: parses, only `workflow_dispatch` trigger, top-level
  `contents: read`, `id-token: write` only on prepare/publish,
  timeouts 5/15/5, no `secrets.` references, every `run:` block
  passes `bash -n`. **Never executed** (`act`/dispatch) in this repo.

### 3. Integration / e2e (local, in-memory store + local builder)
Scripted flow: create user/project → upload plain-site ZIP → build
(local adapter) → publish → serve → assert content + SPA fallback/404
behaviour → second deploy → rollback → pause (503) → resume.
Plus failure paths: invalid ZIP leaves active release untouched;
failed build leaves `current` untouched; cross-user access to another
project/deployment/env vars returns 404/403; unknown Host → 404;
hostname map never derived from raw Host header.

### 4. Frontend
Typecheck + production build; manual smoke of dashboard flows against
the local API with dev login. No snapshot theatre.

### 5. Migrations
Apply Goose migrations + RLS policies to a disposable local Postgres
(if installable) and run store tests against pgx implementation;
otherwise record as unverified and gate production on doing it.
RLS test: user A cannot read/write user B rows via direct SQL role.

### 6. Adversarial / review pass
Independent review of auth, ZIP, OIDC, publisher, and queue code;
secret scan of the repo; dependency review. Findings fixed or entered
in RISK_REGISTER.md with owner.

## Not tested locally (manual owner verification)
Real Supabase project (JWKS alg, email verification, RLS in situ),
GitHub App creation/install/webhook delivery, builder dispatch on
GitHub, Cloudflare Tunnel + wildcard SSL on the real zone, Brevo
sending limits/domain auth, Turnstile keys, Datadog entitlement,
Actions billing. Each has a checklist step in RUNBOOK.md /
builder/README.md and an unverified entry in RESEARCH_LOG.md.

## Definition of done for a change
Relevant unit tests added/updated and passing, e2e still green,
docs (DECISIONS/RISK/PROGRESS) updated when behaviour or risk changes,
no new secrets, no workflow execution, no production contact.
