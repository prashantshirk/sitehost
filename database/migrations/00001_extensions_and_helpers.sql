-- +goose Up
-- Extensions + local-Postgres compatibility stubs.
--
-- On Supabase, the `auth` schema, `auth.users`, `auth.uid()` and the
-- anon/authenticated/service_role roles already exist and every stub below
-- is skipped. On vanilla local Postgres (docker-compose.yml) they do not,
-- so guarded stubs are created ONLY if missing, purely so the same
-- migrations apply unchanged in both places. The stubs are never created
-- over a real Supabase auth schema.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'auth') THEN
        CREATE SCHEMA auth;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'auth' AND c.relname = 'users'
    ) THEN
        CREATE TABLE auth.users (
            id    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
            email text
        );
        COMMENT ON TABLE auth.users IS
            'LOCAL DEV STUB ONLY. On Supabase this table is managed by Supabase Auth and this stub is never created.';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_proc p
        JOIN pg_namespace n ON n.oid = p.pronamespace
        WHERE n.nspname = 'auth' AND p.proname = 'uid'
    ) THEN
        -- Mirrors Supabase semantics: subject claim of the request JWT.
        -- Locally the API sets request.jwt.claim.sub per transaction.
        CREATE FUNCTION auth.uid() RETURNS uuid
        LANGUAGE sql STABLE
        AS $fn$
            SELECT NULLIF(current_setting('request.jwt.claim.sub', true), '')::uuid
        $fn$;
    END IF;

    -- Roles Supabase provides; stubbed locally so RLS policies parse/apply.
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
        CREATE ROLE anon NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'authenticated') THEN
        CREATE ROLE authenticated NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'service_role') THEN
        -- BYPASSRLS mirrors Supabase: the Go API connects with a privileged
        -- role and enforces ownership in code; RLS is defence-in-depth for
        -- any direct (PostgREST/anon-key) access path.
        CREATE ROLE service_role NOLOGIN BYPASSRLS;
    END IF;
END
$$;
-- +goose StatementEnd

-- Shared updated_at trigger.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.set_updated_at() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS public.set_updated_at();
-- Deliberately NOT dropping the auth schema / stub roles: on Supabase they
-- are platform-owned, and locally other dev data may reference them.
-- Drop them manually in a disposable local database if ever needed.
