-- +goose Up
CREATE TABLE public.projects (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id        uuid NOT NULL REFERENCES public.profiles (id) ON DELETE CASCADE,
    name            text NOT NULL,
    slug            text NOT NULL UNIQUE,
    framework       text NOT NULL DEFAULT 'plain'
                    CHECK (framework IN ('plain', 'react-vite', 'vue-vite',
                                         'svelte-vite', 'astro', 'angular')),
    root_dir        text NOT NULL DEFAULT '.',
    package_manager text NOT NULL DEFAULT 'npm'
                    CHECK (package_manager IN ('npm', 'pnpm', 'yarn', 'bun', 'none')),
    node_version    text NOT NULL DEFAULT '20'
                    CHECK (node_version ~ '^[0-9]+(\.[0-9]+){0,2}$'),
    spa_fallback    boolean NOT NULL DEFAULT false,
    status          text NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'paused', 'deleted', 'suspended')),
    storage_bytes   bigint NOT NULL DEFAULT 0 CHECK (storage_bytes >= 0),
    current_deployment_id uuid,
    -- Per-project quota overrides; NULL means "use platform default".
    quota_storage_bytes_override   bigint CHECK (quota_storage_bytes_override IS NULL OR quota_storage_bytes_override > 0),
    quota_max_deployments_override integer CHECK (quota_max_deployments_override IS NULL OR quota_max_deployments_override > 0),
    deleted_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    -- Slug becomes a DNS label and a directory name: keep it strict.
    -- Lowercase alphanumerics + interior hyphens, 3-63 chars (DNS label max).
    CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$'),
    CHECK (char_length(name) BETWEEN 1 AND 200),
    -- root_dir is joined onto an extracted tree: no absolute paths, no "..".
    CHECK (root_dir !~ '(^/|(^|/)\.\.(/|$))'),
    CHECK (status <> 'deleted' OR deleted_at IS NOT NULL)
);

CREATE INDEX projects_owner_id_idx ON public.projects (owner_id);
CREATE INDEX projects_slug_idx ON public.projects (slug);
CREATE INDEX projects_status_idx ON public.projects (status);
CREATE INDEX projects_owner_status_idx ON public.projects (owner_id, status);

CREATE TRIGGER projects_set_updated_at
    BEFORE UPDATE ON public.projects
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS public.projects;
