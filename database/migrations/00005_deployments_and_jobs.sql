-- +goose Up
CREATE TABLE public.deployments (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    uuid NOT NULL REFERENCES public.projects (id) ON DELETE CASCADE,
    triggered_by  uuid REFERENCES public.profiles (id) ON DELETE SET NULL,
    source        text NOT NULL
                  CHECK (source IN ('zip', 'github', 'rollback', 'redeploy')),
    status        text NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued', 'building', 'publishing',
                                    'success', 'failed', 'cancelled')),
    commit_sha    text CHECK (commit_sha IS NULL OR commit_sha ~ '^[0-9a-f]{7,64}$'),
    branch        text CHECK (branch IS NULL OR char_length(branch) BETWEEN 1 AND 255),
    framework     text CHECK (framework IS NULL OR framework IN
                  ('plain', 'react-vite', 'vue-vite', 'svelte-vite', 'astro', 'angular')),
    output_bytes  bigint NOT NULL DEFAULT 0 CHECK (output_bytes >= 0),
    error_summary text CHECK (error_summary IS NULL OR char_length(error_summary) <= 2000),
    log_path      text,
    release_id    uuid,
    source_path   text,
    -- For source='rollback': the deployment whose release is re-activated.
    rollback_of_deployment_id uuid REFERENCES public.deployments (id) ON DELETE SET NULL,
    queued_at     timestamptz NOT NULL DEFAULT now(),
    started_at    timestamptz,
    finished_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (started_at IS NULL OR started_at >= queued_at),
    CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at),
    CHECK (status NOT IN ('success', 'failed', 'cancelled') OR finished_at IS NOT NULL)
);

CREATE INDEX deployments_project_id_idx ON public.deployments (project_id);
CREATE INDEX deployments_triggered_by_idx ON public.deployments (triggered_by);
CREATE INDEX deployments_status_idx ON public.deployments (status);
CREATE INDEX deployments_project_created_idx
    ON public.deployments (project_id, created_at DESC);
CREATE INDEX deployments_rollback_of_idx
    ON public.deployments (rollback_of_deployment_id)
    WHERE rollback_of_deployment_id IS NOT NULL;

-- Durable FIFO work queue. Global concurrency is 1: a worker claims the
-- oldest queued row with SELECT ... FOR UPDATE SKIP LOCKED ordered by
-- created_at (see partial index below), sets state='running' + locked_by.
CREATE TABLE public.deployment_jobs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id uuid NOT NULL UNIQUE REFERENCES public.deployments (id) ON DELETE CASCADE,
    state         text NOT NULL DEFAULT 'queued'
                  CHECK (state IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    attempts      integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    locked_at     timestamptz,
    locked_by     text,
    run_after     timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (state <> 'running' OR (locked_at IS NOT NULL AND locked_by IS NOT NULL))
);

CREATE INDEX deployment_jobs_deployment_id_idx
    ON public.deployment_jobs (deployment_id);
-- FIFO claim path: oldest claimable job first.
CREATE INDEX deployment_jobs_fifo_claim_idx
    ON public.deployment_jobs (run_after, created_at)
    WHERE state = 'queued';
CREATE INDEX deployment_jobs_state_created_idx
    ON public.deployment_jobs (state, created_at);

CREATE TRIGGER deployment_jobs_set_updated_at
    BEFORE UPDATE ON public.deployment_jobs
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS public.deployment_jobs;
DROP TABLE IF EXISTS public.deployments;
