# AGENTS.md

Local-first static hosting platform. Read `docs/EXECUTION_PLAN.md`, `docs/TASK_BOARD.md`,
`docs/SECURITY_THREAT_MODEL.md` before changing code.

Hard boundaries for this assignment:
- Local build/test only. Never connect to Azure VMs, production Supabase, Cloudflare, or any remote server.
- Never run GitHub Actions / workflows (`act`, dispatch, rerun). Builder workflow YAML is an authored artifact in `builder/workflows/`, deliberately NOT under `.github/workflows/`, so pushing this repo triggers nothing.
- Never deploy. `deploy/` files are templates for the owner to apply manually later.
- No paid resources, trials, or production secrets. `.env.example` placeholders only.
- Customer builds never run on VM1/VM2 in production mode. The local builder adapter is gated to `PLATFORM_ENV=local` and refuses to start otherwise.
- Every project operation checks ownership in Go; RLS is defence-in-depth, not the only check.
- A failed deployment must never replace the active release. Immutable releases + atomic `current` symlink only.
- Never derive filesystem paths from an untrusted Host header; explicit hostname map only.
