-- +goose Up
ALTER TABLE public.projects
    ADD COLUMN preview_deployments boolean NOT NULL DEFAULT false;
ALTER TABLE public.deployments
    ADD COLUMN environment text NOT NULL DEFAULT 'production'
        CHECK (environment IN ('production', 'preview')),
    ADD COLUMN commit_message text,
    ADD COLUMN commit_author text;

-- +goose Down
DELETE FROM public.deployments WHERE environment = 'preview';
ALTER TABLE public.deployments
    DROP COLUMN IF EXISTS commit_author,
    DROP COLUMN IF EXISTS commit_message,
    DROP COLUMN IF EXISTS environment;
ALTER TABLE public.projects DROP COLUMN IF EXISTS preview_deployments;
