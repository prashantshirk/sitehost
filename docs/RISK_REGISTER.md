# SiteHost risk register

Likelihood/impact: L/M/H, judged for a small free-tier launch.
Owner = who acts. Review when any production step is executed.

| ID | Risk | L | I | Mitigation in design | Residual / owner |
|----|------|---|---|---|---|
| R1 | Customer build code exfiltrates data from build job (network egress on GitHub runners is open) | H | M | Build job holds only source + public env vars; no OIDC, no credentials, no cache; secret-looking env names refused | Source code itself is visible to its own build — inherent. Owner: keep public-var rule strict in API/UI copy |
| R2 | Actions minutes cost surprise (private builder repo) | M | M | Standard runners, 5/15/5 timeouts, queue concurrency 1, 1-day artifacts, quotas/verified email before deploy | Minutes/rates unverified (RESEARCH_LOG). Owner: spending limit + alert before launch |
| R3 | Builder repo/workflow tampered with → OIDC trust abused | L | H | Private repo, protected main, OIDC pinned to repo + workflow_ref, actions pinned to SHAs before prod, no stored secrets to steal | A tampered workflow could still request source/publish for a live deployment. Owner: branch protection, review builder changes like prod code |
| R4 | OIDC verification bug (aud/iss/claim checks) | M | H | Exact-match claims, JWKS sig verify, forged-token tests | Owner/lead: adversarial tests before prod (TEST_STRATEGY) |
| R5 | Malicious ZIP/archive (traversal, symlink, bomb, duplicates) | H | H | Same validator in API, builder, publisher; streaming size accounting; validate-before-write | New archive tricks. Keep validator tests adversarial |
| R6 | Cross-tenant IDOR | M | H | Ownership check in Go on every operation + RLS second layer + cross-user tests | New endpoints must add checks; review checklist |
| R7 | VM1 disk full (releases + temp) takes sites down | M | H | Quotas (100 MiB/project output, account cap), retention 3, temp-space checks, disk-full runbook | Owner: disk alerting; no R2 fallback in v1 (ADR-8) |
| R8 | VM2 down → no deploys/logins, but sites must stay up | M | M | Serving path (VM1 nginx/publisher + tunnel) independent of API/DB | New deploys/rollbacks unavailable until VM2 returns. Runbook covers |
| R9 | VM1 down → all sites down | L | H | Immutable releases make rebuild/restore mechanical; backups of release tree + hostname map | Single point of failure accepted in v1. Owner: backup/restore drill |
| R10 | GitHub App private key / webhook secret leak | L | H | Keys only on VM2, never in builder/repo/inputs; rotation runbook | Owner: file perms, secret storage, rotation drill |
| R11 | Publisher HMAC key leak → forged publishes | L | H | Short-lived bound tokens, replay records, slug/hash binding | Rotate key = invalidate in-flight deploys only. Runbook |
| R12 | Env-var encryption key loss/leak | L | H | AES-256-GCM at rest, masked in API, public/private split | Loss = users re-enter vars. Owner: key backup offline |
| R13 | Supabase free-tier limits/pausing, auth changes | M | M | JWKS verification (no shared secret), store interface isolates DB | Unverified limits. Owner: check project settings/limits at setup |
| R14 | Cloudflare Tunnel/SSL behaviour differs on owner's zone | M | M | Flat subdomains fit Universal SSL; templates only, manual setup | Verify wildcard + cert in dashboard before announcing |
| R15 | Brevo/Turnstile/Datadog limits or entitlement assumed wrongly | M | L | Provider interfaces, log-only email fallback, monitoring optional | All unverified (RESEARCH_LOG). Owner verifies before enabling |
| R16 | Queue stuck (builder run lost/cancelled, callback never arrives) | M | M | Publish job reports failures; stale-deployment sweeper marks timed-out deploys failed | Sweeper must exist + be tested. Runbook: stuck queue |
| R17 | Supply-chain: compromised action or npm package in customer build | M | M | Pin actions to SHAs; frozen lockfiles; build job credential-free | Customer deps are customer's risk to their own site; platform risk contained by R1 design |
| R18 | Abuse: crypto-mining/spam sites, quota gaming | M | M | Verified email, quotas, rate limits, preset-only builds, timeouts, admin pause | Owner: abuse contact + takedown process before public launch |
| R19 | Clock skew VM1/VM2 breaks token expiry | L | M | NTP on both VMs; small skew allowance in verification | Check in runbook health checks |
| R20 | Local builder accidentally enabled in production | L | H | Hard gate `PLATFORM_ENV=local`, refuses otherwise (ADR-3) | Test the refusal; never set local in prod env files |
