# Database

Postgres schema for the platform. Migrations are [Goose](https://github.com/pressly/goose)
SQL format (`-- +goose Up` / `-- +goose Down`), numbered `00001_...` upward.
They apply unchanged on:

- **Vanilla local Postgres 16** (see root `docker-compose.yml`), and
- **Supabase Postgres** (production, applied manually by the owner).

Migration `00001` creates guarded stubs (`auth` schema, `auth.users`,
`auth.uid()`, `anon`/`authenticated`/`service_role` roles) **only if they do
not already exist**. On Supabase they always exist, so nothing is stubbed
over the real auth schema.

## Tables

| Table | Purpose |
|---|---|
| `profiles` | One row per Supabase Auth user (`id` FK → `auth.users`), role `user`/`admin`, verification/suspension/deletion state |
| `projects` | Hosted sites; strict slug, framework preset, status, storage accounting, nullable quota overrides |
| `github_installations` / `github_repositories` | GitHub App installs and linked repos |
| `deployments` | Every deploy attempt (zip/github/rollback/redeploy) and its outcome |
| `deployment_jobs` | Durable FIFO queue (global concurrency 1, `FOR UPDATE SKIP LOCKED` claim) |
| `project_env_vars` | AES-256-GCM ciphertext + 12-byte nonce only; plaintext never stored |
| `notifications` | In-app notifications |
| `audit_logs` | Admin-visible audit trail (JSONB metadata) |
| `webhook_deliveries` | GitHub delivery-ID dedupe (insert-first, conflict = replay) |

## RLS

Row Level Security is enabled on every table as **defence-in-depth**. The Go
API connects with a privileged role (Supabase `service_role` / direct
`DATABASE_URL`), which bypasses RLS by design, and enforces ownership in
code on every operation. Policies exist so any direct-access path
(PostgREST + anon key + user JWT) can only see the caller's own rows:
profiles self, projects/github/env-vars by owner, deployments via project
owner, notifications self, audit logs admin-only (`public.is_admin()`),
`deployment_jobs`/`webhook_deliveries` deny-all for direct access, `anon`
no access anywhere.

## Run locally

```bash
# from repo root: disposable local Postgres (platform/platform, port 5432)
docker compose up -d postgres

# install goose once (pick one)
go install github.com/pressly/goose/v3/cmd/goose@latest
# or download a release binary from the goose GitHub releases page

export DATABASE_URL='postgres://platform:platform@localhost:5432/platform_local?sslmode=disable'
goose -dir database/migrations postgres "$DATABASE_URL" up
goose -dir database/migrations postgres "$DATABASE_URL" status

# optional synthetic dev data (local only, guarded — see file header)
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f database/seed.sql

# roll back one migration / everything (local only)
goose -dir database/migrations postgres "$DATABASE_URL" down
```

No Docker? Any local Postgres 16 works; create a database whose name
contains `local` or `dev` if you want `seed.sql` to run without the
explicit override.

## Supabase notes (owner, manual — nothing here is executed for you)

1. Create the Supabase project yourself; enable email auth (+ OAuth if wanted).
2. Get the **direct** connection string (Project Settings → Database).
   Use the direct/session connection for migrations, not the transaction
   pooler (Goose DDL + advisory behaviour is safest on a direct connection).
3. Run the same `goose ... up` command with that `DATABASE_URL`. Do **not**
   run `seed.sql` against Supabase.
4. The API uses `SUPABASE_URL` + JWT verification (JWKS) for user auth and
   the service-role/direct connection server-side only. The service-role key
   must never reach the browser or the dashboard bundle.
5. Profile rows are created by the API on first authenticated request
   (no INSERT policy for `authenticated` on `profiles`, by design).
6. Before first production migration, take a backup/snapshot in the
   Supabase dashboard and test the exact migration set on a local copy.
