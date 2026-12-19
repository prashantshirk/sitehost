-- +goose Up
CREATE TABLE public.github_installations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id        uuid NOT NULL REFERENCES public.profiles (id) ON DELETE CASCADE,
    installation_id bigint NOT NULL UNIQUE CHECK (installation_id > 0),
    account_login   text NOT NULL,
    account_type    text NOT NULL DEFAULT 'User'
                    CHECK (account_type IN ('User', 'Organization')),
    suspended_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (char_length(account_login) BETWEEN 1 AND 100)
);

CREATE INDEX github_installations_owner_id_idx
    ON public.github_installations (owner_id);

CREATE TRIGGER github_installations_set_updated_at
    BEFORE UPDATE ON public.github_installations
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

CREATE TABLE public.github_repositories (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    installation_id   uuid NOT NULL REFERENCES public.github_installations (id) ON DELETE CASCADE,
    owner_id          uuid NOT NULL REFERENCES public.profiles (id) ON DELETE CASCADE,
    github_repo_id    bigint NOT NULL UNIQUE CHECK (github_repo_id > 0),
    full_name         text NOT NULL,
    default_branch    text NOT NULL DEFAULT 'main',
    production_branch text NOT NULL DEFAULT 'main',
    project_id        uuid REFERENCES public.projects (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (full_name ~ '^[^/[:space:]]+/[^/[:space:]]+$'),
    CHECK (char_length(default_branch) BETWEEN 1 AND 255),
    CHECK (char_length(production_branch) BETWEEN 1 AND 255)
);

CREATE INDEX github_repositories_installation_id_idx
    ON public.github_repositories (installation_id);
CREATE INDEX github_repositories_owner_id_idx
    ON public.github_repositories (owner_id);
CREATE INDEX github_repositories_project_id_idx
    ON public.github_repositories (project_id) WHERE project_id IS NOT NULL;

CREATE TRIGGER github_repositories_set_updated_at
    BEFORE UPDATE ON public.github_repositories
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS public.github_repositories;
DROP TABLE IF EXISTS public.github_installations;
