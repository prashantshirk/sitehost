# SiteHost decisions (ADR-style)

Format: context → decision → consequences. Date = 2026-12-19 unless noted.
Status: accepted for the local-first build; production items are manual
owner steps, not yet executed.

## ADR-1: Monorepo, one Go module

- **Context:** API (VM2) and publisher (VM1) share domain types, token
  formats, and validation rules; a solo maintainer.
- **Decision:** one repo (`sitehost`), one Go module at the root,
  `apps/api` + `services/publisher` commands, shared `internal/`
  packages, React dashboard in `apps/web`.
- **Consequences:** two binaries from one module; shared code cannot
  drift; no multi-module versioning overhead. Builder workflow is the
  exception — it lives in a separate private repo (ADR-4).

## ADR-2: Store interface — in-memory local, pgx/Postgres production

- **Context:** local development and tests must run with zero
  credentials and no Docker/Postgres; production uses Supabase Postgres.
- **Decision:** domain logic depends on a store interface. In-memory
  implementation for local/test; pgx implementation for production.
  RLS policies are defence-in-depth; ownership is always checked in Go.
- **Consequences:** full local e2e without external services; the pgx
  path must be exercised against disposable Postgres before production;
  behaviour differences between stores are a standing test risk
  (see TEST_STRATEGY.md).

## ADR-3: Local builder gated to PLATFORM_ENV=local

- **Context:** convenient local builds vs. the rule that customer code
  never runs on platform VMs in production.
- **Decision:** a local builder adapter executes preset commands only
  when `PLATFORM_ENV=local`, with a scrubbed environment, and refuses
  to start otherwise. Production dispatches the central builder
  workflow and refuses local execution.
- **Consequences:** local e2e is real; a misconfigured production env
  fails closed instead of running untrusted code on VM1/VM2.

## ADR-4: Builder workflow outside .github/workflows, separate private repo

- **Context:** pushing the platform repo must trigger nothing; customer
  builds need isolation from platform code and secrets.
- **Decision:** workflow authored at `builder/workflows/` in this repo;
  owner copies it (plus `builder/scripts/`) into a separate private
  `sitehost-builder` repo at `.github/workflows/`. `workflow_dispatch`
  only — no push/pull_request triggers, no stored secrets.
- **Consequences:** platform repo stays inert; builder repo compromise
  surface is small and auditable; owner has a manual copy/update step
  (checklist in builder/README.md).

## ADR-5: Publisher HMAC deployment tokens

- **Context:** the builder must deliver output to the publisher (VM1)
  without any long-lived credential in GitHub.
- **Decision:** platform API mints a short-lived HMAC token bound to
  deployment ID + project slug + output SHA-256 + expiry +
  single-purpose claim, only after OIDC verification (ADR-6).
  Publisher verifies, records used deployment IDs, rejects replays and
  slug/hash mismatches, re-validates the archive, then atomically
  activates an immutable release.
- **Consequences:** leaked token is minutes-lived and single-use in
  effect; publisher needs only the HMAC key, no DB access; clock sync
  between VM1/VM2 matters (NTP).

## ADR-6: GitHub OIDC for builder → platform authentication

- **Context:** prepare/publish jobs need source access and publish
  rights; storing platform secrets in the builder repo would put them
  one workflow-edit away from customer code.
- **Decision:** `id-token: write` on prepare/publish only; platform API
  verifies GitHub OIDC JWT (issuer, JWKS signature, audience
  `sitehost-platform-api`, expiry, exact `repository` and
  `workflow_ref` claims) before releasing a signed source URL, a
  single-repo installation token, or a publish token. Build job gets
  no OIDC and no credentials.
- **Consequences:** zero stored builder secrets; trust is pinned to one
  repo + one workflow file; API must implement JWKS verification
  correctly (test with forged/wrong-claim tokens).

## ADR-7: Flat subdomains only

- **Context:** Cloudflare Universal SSL covers first-level subdomains
  only; per-project DNS/certs do not scale for a solo operator.
- **Decision:** sites are `<slug>.<domain>` (one label), one wildcard
  DNS record → Cloudflare Tunnel → nginx/publisher with an explicit
  hostname→slug map. No custom domains, no multi-level subdomains in v1.
- **Consequences:** zero per-project DNS/cert work; slug rules are
  DNS-label rules; custom domains are a future ADR, not a config tweak.

## ADR-8: No R2 / Redis / Kubernetes in v1

- **Context:** free-tier, two-VM reality; every extra system is an
  operational and billing risk.
- **Decision:** releases on VM1 local disk (immutable dirs, retention 3,
  atomic `current` symlink); queue is in-process FIFO (concurrency 1)
  backed by Postgres state; systemd + nginx, no containers required in
  production path. No object storage, no Redis, no k8s.
- **Consequences:** VM1 disk is the capacity limit (quotas + disk-full
  runbook); queue throughput is deliberately 1 build at a time; revisit
  only with real usage data. Sites stay up if VM2 (API/queue) is down,
  because serving does not depend on the control plane.

## ADR-9: Preview deployments

- **Context:** branches and uploads need to be viewable without touching
  the production site.
- **Decision:** push previews are opt-in per project. Each preview is its
  own site directory and hostname `<slug>--<8 hex>.<domain>`, stable per
  branch (per deployment for ZIP). Promote rebuilds the previewed commit
  as a production deployment instead of copying preview output.
- **Consequences:** nginx map/root layout is unchanged; preview storage
  counts against the account; only 5 previews per project stay live; ZIP
  previews cannot be redeployed, rolled back or promoted.

## Owner instruction 2026-12-19
- Do not ask for permission during this build; make reasonable defaults.
- GitHub: touch ONLY the `sitehost` repository (create + push source). Nothing else on GitHub: no other repos, no GitHub App creation, no workflows/Actions, no settings changes elsewhere.
- Default repo visibility: private (per master prompt preference), owner can flip later.
