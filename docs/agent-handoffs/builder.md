# Handoff — builder pipeline + docs (SiteHost)

Date: 2026-12-19. Scope owned: `builder/**`, `docs/RESEARCH_LOG.md`,
`docs/DECISIONS.md`, `docs/RISK_REGISTER.md`, `docs/TEST_STRATEGY.md`,
`docs/RUNBOOK.md`, `docs/PROGRESS.md`, this file. Nothing else edited.
No workflow run/dispatched, no production contact, no commit/push.

## Delivered

- `builder/workflows/build-and-publish.yml` — dispatch-only source
  artifact (not `.github/workflows/`). Inputs: deployment_id,
  project_slug, source_type, framework, root_dir, package_manager,
  node_version (20/22), repository_full_name, commit_sha,
  installation_id; no secrets in inputs. Top-level `contents: read`,
  concurrency per deployment, cancel-in-progress false.
  - prepare (ubuntu-24.04, 5m, id-token: write): input validation,
    OIDC → `POST /api/builder/prepare`, signed ZIP URL or single-repo
    installation token, safe extraction, strips `.git`/`.env*`,
    1-day source artifact with public env only.
  - build (15m, no id-token/credentials/cache): preset commands only
    via `preset-commands.mjs`, frozen lockfile when present, public
    env injection with secret-name refusal, output validation, zip +
    SHA-256, 1-day artifact.
  - publish (5m, id-token: write, `if: always()`): re-validate,
    fresh OIDC → publish token bound to deployment+slug+hash, POST
    ZIP with `X-SiteHost-Deployment-Token`, report complete; failure
    step always reports prepare/build/publish failure.
  - Actions pinned to major versions with pin-to-SHA TODO comments.
- `builder/scripts/validate-output.mjs` — no deps; ≤2000 files,
  ≤100 MiB, root index.html, symlink/special-file/escape rejection;
  exit 0/1/2; importable `validateOutput()`.
- `builder/scripts/preset-commands.mjs` — plain/react/vue/svelte/
  astro/angular plans, npm/pnpm/yarn frozen handling, Angular
  `dist/*/browser` resolution; importable + CLI.
- `builder/scripts/safe-extract.py` — extra helper: ZIP/tar.gz,
  validate-before-write, traversal/symlink/hardlink/duplicate/bomb
  rejection, `--strip-components` for GitHub tarballs.
- `builder/README.md` — private builder repo setup, GitHub App
  permissions (contents/metadata read for source; actions:write only
  on builder repo; two-app split recommended), OIDC trust claims,
  never-add secrets list, cost controls, manual checklist, API
  contract table for the four builder endpoints.
- Docs: RESEARCH_LOG (2026-12-19, official URLs, confirmed vs
  unverified — Actions billing, Brevo, Datadog explicitly unverified,
  no invented numbers), DECISIONS (ADR-1…8), RISK_REGISTER (R1…R20),
  TEST_STRATEGY, RUNBOOK (local dev, production setup order, VM2-down,
  failed deploy, stuck queue, disk full, key rotation, abuse),
  PROGRESS (append-only, started 2026-12-19).

## Verified locally (commands + results)

- Python `yaml.safe_load`: parses; name "SiteHost build and publish";
  only `workflow_dispatch`; 10 inputs; permissions prepare/publish
  `contents:read+id-token:write`, build `contents:read` only;
  timeouts 5/15/5; no `secrets.` references; no pull_request trigger.
- All 6 `run:` blocks extracted → `bash -n` exit 0 each.
- `validate-output.mjs` temp dirs: valid → exit 0; symlink → 1;
  `--max-files 1` exceeded → 1; missing root index.html → 1.
- `preset-commands.mjs`: react+pnpm plan (non-frozen warning), plain
  plan, angular `--resolve-output` → `dist/myapp/browser`, unknown
  preset → exit 2.
- `safe-extract.py`: `py_compile` ok; traversal ZIP → exit 1 with no
  partial extraction; good ZIP → exit 0.

## Contract needs from lead/API implementation

1. Builder endpoints per builder/README.md table, with OIDC claim
   verification (iss/JWKS/aud/repository/workflow_ref) + deployment
   state/slug/source matching; public_env must contain public vars only.
2. Stale-deployment sweeper (failure reporting is best-effort;
   cancelled runs report nothing).
3. Publish token: HMAC bound to deployment+slug+output_sha256+expiry;
   publisher replay record.
4. Dispatch: actions:write token for builder repo only; inputs are
   non-secret and visible in logs.
