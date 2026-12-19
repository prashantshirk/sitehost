# SiteHost builder

Central build pipeline for SiteHost. Customer code is built on
GitHub-hosted runners in a **separate private builder repository**, never
on the platform VMs and never in the platform repository.

```
builder/
  workflows/build-and-publish.yml   source artifact — copy to the private
                                    builder repo at .github/workflows/
  scripts/validate-output.mjs       output limits (<=2000 files, <=100 MiB,
                                    index.html, no symlinks/escapes)
  scripts/preset-commands.mjs       fixed install/build commands per preset
  scripts/safe-extract.py           safe ZIP/tar.gz extraction
```

The workflow is deliberately **not** under `.github/workflows/` in this
repo, so pushing SiteHost triggers nothing. It is authored and validated
locally (YAML parse, `bash -n` on every `run:` block, script unit checks);
it has never been dispatched from this workspace.

## How a deployment flows

1. **Platform API** (VM2) accepts a deployment, enqueues it (FIFO,
   concurrency 1), and dispatches the builder workflow via the GitHub
   REST API with non-secret inputs only: deployment ID, slug, source
   type, preset, root dir, package manager, Node version, and for GitHub
   sources the repo/commit/installation ID.
2. **prepare** (5 min, `id-token: write`): proves identity to the
   platform API with a GitHub OIDC token (audience
   `sitehost-platform-api`). The API verifies issuer, signature (GitHub
   JWKS), audience, expiry, `repository` = builder repo, and
   `workflow_ref` = this workflow, then returns either a minutes-lived
   signed source-ZIP URL or a GitHub App installation token scoped to
   the single customer repo (read-only, 1 h). Source is extracted with
   `safe-extract.py`; `.git` and `.env*` are stripped. Source + public
   env vars are passed on as a 1-day artifact.
3. **build** (15 min, **no** `id-token`, no credentials, no dependency
   cache): runs the fixed preset commands from `preset-commands.mjs`
   (`plain` copy; `react`/`vue`/`svelte`/`astro` → `dist`;
   `angular` → `dist/*/browser`), with frozen-lockfile installs when a
   lockfile exists. Only **public** build env vars are injected — assume
   customer code can read and exfiltrate anything in this job. Output is
   validated (`validate-output.mjs`), zipped, checksummed, uploaded as
   a 1-day artifact.
4. **publish** (5 min, `id-token: write`, runs even if prepare/build
   failed so failures are reported): re-downloads, verifies SHA-256,
   re-extracts and re-validates, then exchanges a fresh OIDC token for a
   single-deployment publish token bound to deployment + slug + output
   hash, POSTs the ZIP to the publisher, and reports completion. On any
   failure it reports `failed` to the platform API (best-effort; the
   API's stale-deployment sweeper is the backstop).

The publisher independently validates the token and archive, writes an
immutable release, and atomically swaps the `current` symlink. A failed
deployment never replaces the active release.

## Platform API contract (builder endpoints)

All require `Authorization: Bearer <GitHub OIDC JWT>` and claim checks
above. The API must also check the deployment exists, is in a buildable
state, and matches the slug/source in the request — OIDC proves *which
workflow* is calling, not that the deployment is legitimate.

| Endpoint | Request | Response |
|---|---|---|
| `POST /api/builder/prepare` | deployment_id, project_slug, source_type, repository_full_name, commit_sha, installation_id | `{download_url}` (zip) or `{installation_token}` (github), plus `{public_env}` |
| `POST /api/builder/publish-token` | deployment_id, project_slug, output_sha256 | `{publish_url, publish_token}` (minutes-lived, single deployment) |
| `POST /api/builder/complete` | deployment_id, output_sha256, status | 2xx |
| `POST /api/builder/failed` | deployment_id, status, prepare_result, build_result | 2xx |

## GitHub App permissions

One GitHub App, two narrowly-scoped uses. Prefer **two apps** if you want
dispatch rights fully separated from customer-repo read access:

- **Customer source access** (installed by users on their repos):
  repository permissions `contents: read`, `metadata: read`. Nothing
  else. Webhook subscribed to `push` (and installation events) with a
  high-entropy webhook secret held only by the platform API.
  Installation tokens minted per deployment, scoped to the one repo,
  read-only, 1-hour expiry — handed only to the prepare job, masked.
- **Builder dispatch** (installed only on the private builder repo):
  repository permission `actions: write` on that repo only, used by the
  platform API to call
  `POST /repos/{owner}/{builder-repo}/actions/workflows/build-and-publish.yml/dispatches`.
  If the same app is used for both, its installation on customer repos
  must not grant `actions: write` — another reason to split apps.

The App private key(s) live only on VM2 (platform API), never in the
builder repo, never in workflow inputs.

## Secrets that must NEVER be added to the builder repo

No repository/organization/environment secrets at all. Specifically never:
GitHub App private keys, Supabase service-role/secret keys, publisher
HMAC key, env-var encryption key, database URLs, Cloudflare tokens,
personal access tokens, customer env var values. The only configuration
is the `PLATFORM_API_URL` repository **variable** (and optionally
`PLATFORM_OIDC_AUDIENCE`). If a future change seems to need a secret in
the builder, the design is wrong — route it through the OIDC exchange
instead. Also never add `pull_request` triggers, `secrets: inherit`, or
self-hosted runners to this workflow.

## OIDC trust configuration (platform API side)

- Issuer: `https://token.actions.githubusercontent.com`; verify RS256
  signature against `https://token.actions.githubusercontent.com/.well-known/jwks`,
  with key caching and rotation handling.
- Audience: exactly `sitehost-platform-api` (or your configured value).
- `repository` claim: exactly `<owner>/sitehost-builder` (private repo).
- `workflow_ref` claim: exactly
  `<owner>/sitehost-builder/.github/workflows/build-and-publish.yml@refs/heads/main`
  (adjust branch if you dispatch from another ref — and then only that).
- `exp`/`nbf`/`iat` within small clock skew; reject tokens older than
  the job could legitimately be.
- Log deployment ID + run ID (`run_id` claim) for audit; never log tokens.

## Cost controls

- Standard GitHub-hosted `ubuntu-24.04` runners only (no larger runners).
- Hard timeouts: 5 + 15 + 5 minutes per deployment.
- Platform queue concurrency 1 — at most one builder run at a time.
- Artifacts retained 1 day; no dependency cache (also a security choice).
- Free/included Actions minutes and per-minute rates are
  **account/plan-specific and unverified here** — check the billing page
  for the account that owns the builder repo before launch, set a
  spending limit/alert, and re-check after the first real builds.
  Private-repo minutes are not the same as public-repo minutes.
- Abuse controls live in the platform (quotas, rate limits, verified
  email before deploying); the builder assumes dispatch is gated.

## Manual setup checklist (owner, production)

- [ ] Create private repo `<owner>/sitehost-builder`; disable forking
      if the plan allows; protect `main` (only owner can push).
- [ ] Copy `build-and-publish.yml` → `.github/workflows/`, copy
      `builder/scripts/` → `builder/scripts/` (same relative paths).
- [ ] Pin every `uses:` action to a full commit SHA; re-pin on updates.
- [ ] Set Actions permissions: default `GITHUB_TOKEN` read-only;
      workflow permissions cannot be elevated by the workflow beyond
      what is declared (already minimal).
- [ ] Add repository variable `PLATFORM_API_URL=https://api.<domain>`.
- [ ] Create GitHub App(s) with the permissions above; store private
      key + webhook secret only on VM2.
- [ ] Configure platform API OIDC trust (claims above) and builder
      endpoints; dispatch one test deployment of your own plain site.
- [ ] Confirm in the run logs: no tokens printed, build job has no
      OIDC step, artifacts expire after 1 day.
- [ ] Set Actions spending limit/alerts on the owning account.
