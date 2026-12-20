# SiteHost research log

Dated entries, official sources first. **Confirmed** = stated in the
official source linked. **Unverified** = account/plan-specific or not
checked against a live account; do not quote as fact until the owner
verifies it in the relevant dashboard. Nothing here was tested against
production accounts from this workspace (local-only boundary).

## 2026-12-19 — Supabase asymmetric JWT signing keys

- **Confirmed:** Supabase introduced JWT signing keys (asymmetric,
  RSA/ECDSA) with public keys served from
  `/auth/v1/.well-known/jwks.json` on the project URL, and stated:
  "Starting October 1, 2025, all new projects will use asymmetric JWTs
  by default." ES256 is the new-project default; RS256 is also
  supported. Legacy projects used HS256 with a shared JWT secret.
  Source: https://supabase.com/blog/jwt-signing-keys
  Docs: https://supabase.com/docs/guides/auth/signing-keys and
  https://supabase.com/docs/guides/auth/jwts
- **Implication for SiteHost:** the API verifies user JWTs via JWKS
  (RS256/ES256, `kid` selection, iss/aud/exp checks), deriving the JWKS
  URL as `<SUPABASE_URL>/auth/v1/.well-known/jwks.json`. HS256 is only a
  legacy fallback when a secret is explicitly configured. Never verify
  asymmetric tokens with the anon/service key.
- **Unverified:** the exact algorithm/keys of the owner's future
  production project — check Project Settings → JWT after creation.

## 2026-12-19 — GitHub webhook HMAC validation

- **Confirmed:** deliveries carry `X-Hub-Signature-256: sha256=<hex>`
  = HMAC-SHA256(webhook secret, raw request body). Validate over the
  raw body before parsing, compare in constant time (never `==`).
  Official test vector: secret `It's a Secret to Everybody`, payload
  `Hello, World!` →
  `sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17`.
  Source: https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries
- **Implication:** SiteHost unit-tests its verifier against this vector,
  dedupes on `X-GitHub-Delivery`, and only enqueues when repo ID +
  branch match a connected project.

## 2026-12-19 — GitHub App installation tokens

- **Confirmed:** installation access tokens expire after 1 hour and are
  scoped to the installation's repositories and granted permissions;
  they can be further restricted per token request (repository IDs +
  permission subset). Mint via
  `POST /app/installations/{installation_id}/access_tokens` with an
  App JWT signed by the App private key.
  Source: https://docs.github.com/en/rest/apps/installations
  and https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app
- **Implication:** per-deployment token, single repo, `contents: read`
  only, handed only to the builder prepare job (masked, never logged).
  App private key never leaves VM2.

## 2026-12-19 — workflow_dispatch REST API

- **Confirmed:** dispatch with
  `POST /repos/{owner}/{repo}/actions/workflows/{workflow_id}/dispatches`
  (`workflow_id` may be the file name), body `{ref, inputs}`. The
  workflow file must exist on the ref being dispatched. Requires a
  token with `actions: write` on that repo (GitHub App installation
  token or fine-grained PAT). Inputs are visible in run logs/UI —
  never put secrets in them.
  Source: https://docs.github.com/en/rest/actions/workflows
  and https://docs.github.com/en/actions/using-workflows/triggering-a-workflow
- **Implication:** SiteHost dispatches the private builder repo with
  non-secret inputs only; all credential exchange happens via OIDC
  inside the run. GitHub OIDC tokens: issuer
  `https://token.actions.githubusercontent.com`, JWKS at
  `/.well-known/jwks`, claims include `repository`, `workflow_ref`,
  `run_id`, `aud`, `exp`.
  Source: https://docs.github.com/en/actions/deployment/security-hardening-your-deployments/about-security-hardening-with-openid-connect

## 2026-12-19 — GitHub Actions billing / free minutes

- **Unverified (account-specific):** included minutes, per-minute
  rates, and multipliers depend on the plan of the account owning the
  private builder repo and change over time. No numbers are recorded
  here because none were verified against the owner's account.
  Public-repo standard-runner usage and private-repo usage are billed
  differently; do not assume "free".
  Source to check: https://docs.github.com/en/billing/managing-billing-for-github-actions/about-billing-for-github-actions
  plus the account's Billing → Actions usage page.
- **Implication:** cost controls are structural (standard runners,
  5/15/5 timeouts, queue concurrency 1, 1-day artifacts); owner sets a
  spending limit/alert before launch and re-checks after first builds.

## 2026-12-19 — Cloudflare Tunnel + Universal SSL wildcard

- **Confirmed (docs):** `cloudflared` makes outbound-only connections;
  public hostnames route to a local service without open inbound ports.
  A wildcard hostname/DNS record can route all subdomains to one
  tunnel. Universal SSL covers the apex and first-level subdomains
  (`*.example.com`); multi-level subdomains (`a.b.example.com`) are
  **not** covered by Universal SSL on a full setup and need an
  Advanced Certificate.
  Sources: https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/
  and https://developers.cloudflare.com/ssl/edge-certificates/universal-ssl/
- **Implication:** SiteHost uses flat subdomains only
  (`<slug>.<domain>`), one wildcard record → tunnel → nginx/publisher.
  No per-project DNS or certificates.
- **Unverified:** behaviour on the owner's actual zone/plan; verify
  wildcard proxying + certificate coverage in the dashboard at setup.

## 2026-12-19 — Cloudflare Turnstile

- **Confirmed (docs):** Turnstile is a CAPTCHA alternative; the widget
  produces a token the server must verify via the `siteverify` endpoint
  with the secret key before trusting it. Tokens are single-use and
  short-lived.
  Source: https://developers.cloudflare.com/turnstile/
- **Implication:** use on signup/login-adjacent abuse-prone forms;
  secret key server-side only; verification failure = reject, never
  fail open. **Unverified:** limits/plan fit for the owner's account.

## 2026-12-19 — Brevo email limits

- **Unverified:** free-tier daily/monthly sending limits, sender/domain
  authentication requirements (SPF/DKIM/DMARC), and IP reputation rules
  were not checked against a live Brevo account and change over time.
  Do not hard-code assumed limits.
  Source to check: https://help.brevo.com/ and the account's plan page.
- **Implication:** email is behind a provider interface with local
  log-only fallback; owner confirms limits + domain authentication
  before enabling production mail.

## 2026-12-19 — Datadog Student Pack / monitoring entitlement

- **Unverified:** whether a Datadog student/GitHub Student Developer
  Pack entitlement applies to the owner, its duration, and included
  products were not verified. Do not design hard dependencies on it.
  Sources to check: https://www.datadoghq.com/ (student program) and
  https://education.github.com/pack
- **Implication:** monitoring config is templated and optional; local
  health checks/logs must suffice without Datadog.

## 2026-12-19 — nginx try_files and map

- **Confirmed (docs):** `try_files` tests file existence in order and
  falls back to a final URI/status; `map` builds a variable from
  another variable (e.g. `$host` → slug) with exact/regex keys and a
  default. `map` is evaluated lazily and is the safe way to turn a
  Host header into a lookup key.
  Sources: https://nginx.org/en/docs/http/ngx_http_core_module.html
  (`try_files`) and https://nginx.org/en/docs/http/ngx_http_map_module.html
- **Implication:** explicit hostname→slug map file generated by the
  publisher; unknown host = 404; never derive a filesystem path
  directly from `$host`. SPA fallback via `try_files $uri $uri/
  /index.html` only where the project enables it, else real 404s.

## 2026-12-19 — ZIP / archive extraction security

- **Confirmed (well-established, OWASP):** untrusted archives must be
  checked for path traversal ("Zip Slip": `../`, absolute and Windows
  drive paths), symlinks/hardlinks, duplicate entries, decompression
  bombs (count + extracted-size caps accounted while streaming, not
  from headers), and special files.
  Source: https://owasp.org/www-community/vulnerabilities/Unrestricted_File_Upload
  and Snyk Zip Slip research: https://snyk.io/research/zip-slip-vulnerability
- **Implication:** one validator design reused in API (upload),
  builder (`builder/scripts/safe-extract.py`, `validate-output.mjs`),
  and publisher (receipt): 25 MB compressed / 100 MiB extracted /
  2000 files, symlink/hardlink/duplicate rejection, containment check
  on every resolved path, validate-all-entries before writing.

## Free-tier verification 2026-12-20
- Supabase Free: 2 active projects, 500 MB DB/project, 50k MAU, 5 GB egress,
  pauses after ~1 week inactivity, no backups, built-in auth email ~2/hour
  team-only (custom SMTP/Brevo required for public registration).
- GitHub Actions private builder repo: GitHub Free includes $12/month
  compute = ~2,000 standard Linux minutes; blocks when spent without a
  payment method. At ~5 min/build that is ~400 builds/month ceiling.
- Implication: Rs0 target holds at small scale; Supabase pausing and
  Actions allowance are the first ceilings. Owner must verify account
  entitlements before launch (COST-01 remains owner-blocked).
