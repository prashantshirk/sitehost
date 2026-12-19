-- +goose Up
-- Row Level Security: defence-in-depth.
--
-- The Go API is the primary authorization layer: it connects with a
-- privileged role (Supabase service_role / direct DATABASE_URL), which
-- BYPASSES RLS by design, and checks ownership in code on every operation.
-- These policies protect any direct-access path (PostgREST with the anon
-- key + a user JWT) so an authenticated user can only ever see own rows.
-- anon gets no policies at all => no access to any table below.

-- Admin check. SECURITY DEFINER so it can read profiles without recursing
-- into the profiles policies; search_path is pinned. The function owner
-- bypasses RLS (FORCE ROW LEVEL SECURITY is intentionally not used).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.is_admin() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = public
AS $$
    SELECT EXISTS (
        SELECT 1 FROM public.profiles
        WHERE id = auth.uid()
          AND role = 'admin'
          AND suspended_at IS NULL
          AND deleted_at IS NULL
    );
$$;
-- +goose StatementEnd

ALTER TABLE public.profiles             ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.projects             ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.github_installations ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.github_repositories  ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.deployments          ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.deployment_jobs      ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.project_env_vars     ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.notifications        ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.audit_logs           ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.webhook_deliveries   ENABLE ROW LEVEL SECURITY;

-- profiles: self read/update, admin read. Privileged columns (role,
-- suspension, deletion) are guarded by the trigger below rather than a
-- policy subquery on profiles itself (which Postgres rejects as policy
-- recursion). The API's privileged role has no auth.uid() claim and is
-- unaffected; a direct-access user JWT cannot escalate itself.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.guard_profile_privileged_columns()
RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    IF auth.uid() IS NOT NULL AND NOT public.is_admin() THEN
        IF NEW.role IS DISTINCT FROM OLD.role
           OR NEW.suspended_at IS DISTINCT FROM OLD.suspended_at
           OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at
           OR NEW.email_verified IS DISTINCT FROM OLD.email_verified
           OR NEW.email IS DISTINCT FROM OLD.email THEN
            RAISE EXCEPTION 'privileged profile columns are API-managed';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER profiles_guard_privileged_columns
    BEFORE UPDATE ON public.profiles
    FOR EACH ROW EXECUTE FUNCTION public.guard_profile_privileged_columns();

CREATE POLICY profiles_select_self ON public.profiles
    FOR SELECT TO authenticated
    USING (id = auth.uid() OR public.is_admin());
CREATE POLICY profiles_update_self ON public.profiles
    FOR UPDATE TO authenticated
    USING (id = auth.uid())
    WITH CHECK (id = auth.uid());
-- No INSERT/DELETE policy: profile creation/deletion happens via the API
-- (service role) after Supabase Auth signup.

-- projects: SELECT own only. All writes go through the Go API (quotas,
-- reserved slugs, status transitions are API-enforced; direct PostgREST
-- writes would bypass them, so they are not granted).
CREATE POLICY projects_select_own ON public.projects
    FOR SELECT TO authenticated
    USING (owner_id = auth.uid() OR public.is_admin());

-- github_installations / github_repositories: owner only, admin read.
CREATE POLICY github_installations_select_own ON public.github_installations
    FOR SELECT TO authenticated
    USING (owner_id = auth.uid() OR public.is_admin());

CREATE POLICY github_repositories_select_own ON public.github_repositories
    FOR SELECT TO authenticated
    USING (owner_id = auth.uid() OR public.is_admin());

-- deployments: read via project ownership, admin read. Writes are API-only
-- (queue/status transitions must go through the Go service).
CREATE POLICY deployments_select_own ON public.deployments
    FOR SELECT TO authenticated
    USING (
        public.is_admin()
        OR EXISTS (
            SELECT 1 FROM public.projects pr
            WHERE pr.id = deployments.project_id AND pr.owner_id = auth.uid()
        )
    );

-- deployment_jobs, webhook_deliveries: internal tables.
-- RLS enabled with NO authenticated policies => deny-all for direct access.
-- Only the API's privileged role (RLS-bypassing) touches them.

-- project_env_vars: owner via project, admin read. NOTE: ciphertext only;
-- even the owner row exposes no plaintext. The API still masks on read.
CREATE POLICY project_env_vars_select_own ON public.project_env_vars
    FOR SELECT TO authenticated
    USING (
        public.is_admin()
        OR EXISTS (
            SELECT 1 FROM public.projects pr
            WHERE pr.id = project_env_vars.project_id AND pr.owner_id = auth.uid()
        )
    );

-- notifications: self read only; mark-read goes through the API.
CREATE POLICY notifications_select_own ON public.notifications
    FOR SELECT TO authenticated
    USING (user_id = auth.uid() OR public.is_admin());

-- audit_logs: admin read only; writes are API-only.
CREATE POLICY audit_logs_select_admin ON public.audit_logs
    FOR SELECT TO authenticated
    USING (public.is_admin());

-- Table privileges for the direct-access roles. RLS still filters rows;
-- without GRANTs PostgREST returns permission errors even with policies.
-- Guarded so this is a no-op error-free step if a role is absent.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'authenticated') THEN
        -- SELECT-only direct access (profiles: name update via policy+guard).
        GRANT SELECT, UPDATE ON public.profiles TO authenticated;
        GRANT SELECT ON
            public.projects, public.github_installations,
            public.github_repositories, public.project_env_vars,
            public.deployments, public.audit_logs, public.notifications
            TO authenticated;
        -- deployment_jobs / webhook_deliveries: intentionally no grants.
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'service_role') THEN
        GRANT ALL ON ALL TABLES IN SCHEMA public TO service_role;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP POLICY IF EXISTS audit_logs_select_admin ON public.audit_logs;
DROP POLICY IF EXISTS notifications_update_own ON public.notifications;
DROP POLICY IF EXISTS notifications_select_own ON public.notifications;
DROP POLICY IF EXISTS project_env_vars_delete_own ON public.project_env_vars;
DROP POLICY IF EXISTS project_env_vars_update_own ON public.project_env_vars;
DROP POLICY IF EXISTS project_env_vars_insert_own ON public.project_env_vars;
DROP POLICY IF EXISTS project_env_vars_select_own ON public.project_env_vars;
DROP POLICY IF EXISTS deployments_select_own ON public.deployments;
DROP POLICY IF EXISTS github_repositories_delete_own ON public.github_repositories;
DROP POLICY IF EXISTS github_repositories_update_own ON public.github_repositories;
DROP POLICY IF EXISTS github_repositories_insert_own ON public.github_repositories;
DROP POLICY IF EXISTS github_repositories_select_own ON public.github_repositories;
DROP POLICY IF EXISTS github_installations_delete_own ON public.github_installations;
DROP POLICY IF EXISTS github_installations_update_own ON public.github_installations;
DROP POLICY IF EXISTS github_installations_insert_own ON public.github_installations;
DROP POLICY IF EXISTS github_installations_select_own ON public.github_installations;
DROP POLICY IF EXISTS projects_delete_own ON public.projects;
DROP POLICY IF EXISTS projects_update_own ON public.projects;
DROP POLICY IF EXISTS projects_insert_own ON public.projects;
DROP POLICY IF EXISTS projects_select_own ON public.projects;
DROP POLICY IF EXISTS profiles_update_self ON public.profiles;
DROP POLICY IF EXISTS profiles_select_self ON public.profiles;

ALTER TABLE public.webhook_deliveries   DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.audit_logs           DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.notifications        DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.project_env_vars     DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.deployment_jobs      DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.deployments          DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.github_repositories  DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.github_installations DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.projects             DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.profiles             DISABLE ROW LEVEL SECURITY;

DROP TRIGGER IF EXISTS profiles_guard_privileged_columns ON public.profiles;
DROP FUNCTION IF EXISTS public.guard_profile_privileged_columns();
DROP FUNCTION IF EXISTS public.is_admin();
