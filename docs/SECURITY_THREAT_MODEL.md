# Security threat model

Assets: user accounts, project source/output, platform secrets (Supabase service key,
GitHub App private key, publisher HMAC key, env-var encryption key), VM disk, other tenants' sites.

| Threat | Control |
|---|---|
| IDOR / cross-tenant access | Ownership check on every project/deployment/env operation in Go; RLS policies as second layer; tests for cross-user IDs |
| Forged JWT | Supabase JWKS (RS256/ES256) verification with iss/aud/exp checks; HS256 only with configured legacy secret; dev tokens only when `PLATFORM_ENV=local`, rejected otherwise |
| Unverified email deploying | `email_verified` claim/profile gate before deployment creation |
| Malicious ZIP (traversal, absolute/Windows paths, symlinks, hardlinks, bombs, duplicates, nesting, count/size) | Central validator: 25 MB compressed, 100 MB extracted, 2000 files, depth cap, duplicate rejection, symlink/hardlink rejection, path cleaning + containment check on extract, streaming size accounting (never trust header sizes alone) |
| Host-header path injection | Explicit hostname->slug map file; unknown host = 404; slug regex-validated before any path join |
| Customer build stealing publish credentials | Production builds on GitHub-hosted runners; build job has no publish token; publish job gets short-lived deployment-scoped HMAC token; local builder gated to local env with scrubbed environment |
| Artifact replay across deployments | Deployment token binds deployment ID + project slug + expiry + single-purpose claim; publisher records used deployment IDs and rejects replays for a different slug |
| Forged/replayed GitHub webhook | HMAC-SHA256 `X-Hub-Signature-256` constant-time verify over raw body; delivery-ID dedupe table; branch + repo ID match before enqueue |
| Queue abuse / concurrent deploys | Global FIFO, concurrency 1, per-account project/storage quotas, rate limits on sensitive endpoints, body size limits |
| Secret leakage in logs | Redaction filter for known secret values + token-shaped strings; env var values encrypted AES-256-GCM at rest, masked in API |
| Failed deploy taking site down | Immutable release dirs, validate-then-atomic-symlink; failure leaves `current` untouched; retention keeps 3, never deletes active |
| Disk exhaustion | Quotas checked in API and publisher incl. temp space; output 100 MB/project, 500 MB/account |
| SSRF via provider URLs | Provider base URLs from server config only, never user input |
| Preview site outliving its project's controls, or squatting a preview name | Pause, suspend and delete cover every preview site and fail if the publisher does; publish re-checks project status before and after; user slugs cannot contain `--`; previews send `noindex`; push previews are opt-in and capped (2 active per project, 5 per account, 5 live previews per project) |
| XSS in dashboard | React escaping, no `dangerouslySetInnerHTML` for user data, security headers, strict CORS allowlist |

Out of scope initially: custom domains, SSR/functions, teams, billing (see architecture non-goals).
Residual risks: see RISK_REGISTER.md.
