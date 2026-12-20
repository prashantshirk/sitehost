-- +goose Up
-- Release slugs when projects are soft-deleted so failed/removed projects
-- do not permanently lock subdomains.
ALTER TABLE public.projects DROP CONSTRAINT IF EXISTS projects_slug_key;
DROP INDEX IF EXISTS public.projects_slug_idx;
CREATE UNIQUE INDEX projects_slug_active_idx
    ON public.projects (slug) WHERE status <> 'deleted';
CREATE INDEX projects_slug_idx ON public.projects (slug);

-- +goose Down
DROP INDEX IF EXISTS public.projects_slug_active_idx;
ALTER TABLE public.projects ADD CONSTRAINT projects_slug_key UNIQUE (slug);
