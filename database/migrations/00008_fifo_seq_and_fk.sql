-- +goose Up
-- Strict FIFO: identical created_at timestamps must not reorder the queue.
ALTER TABLE public.deployment_jobs
    ADD COLUMN seq bigint GENERATED ALWAYS AS IDENTITY;
CREATE INDEX deployment_jobs_fifo_seq_idx
    ON public.deployment_jobs (state, seq);

-- Clear orphan pointers so the FK cannot fail mid-deploy.
UPDATE public.projects SET current_deployment_id = NULL
WHERE current_deployment_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM public.deployments d WHERE d.id = projects.current_deployment_id);

-- Referential integrity for the live-release pointer.
ALTER TABLE public.projects
    ADD CONSTRAINT projects_current_deployment_fk
    FOREIGN KEY (current_deployment_id)
    REFERENCES public.deployments(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE public.projects
    DROP CONSTRAINT IF EXISTS projects_current_deployment_fk;
DROP INDEX IF EXISTS public.deployment_jobs_fifo_seq_idx;
ALTER TABLE public.deployment_jobs DROP COLUMN IF EXISTS seq;
