-- +goose Up
-- Environment variables: values are AES-256-GCM ciphertext only.
-- Plaintext never touches the database; the API masks values on read.
CREATE TABLE public.project_env_vars (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       uuid NOT NULL REFERENCES public.projects (id) ON DELETE CASCADE,
    key              text NOT NULL
                     CHECK (key ~ '^[A-Z_][A-Z0-9_]{0,127}$'),
    value_ciphertext bytea NOT NULL,
    nonce            bytea NOT NULL CHECK (octet_length(nonce) = 12),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, key)
);

CREATE INDEX project_env_vars_project_id_idx
    ON public.project_env_vars (project_id);

CREATE TRIGGER project_env_vars_set_updated_at
    BEFORE UPDATE ON public.project_env_vars
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

CREATE TABLE public.notifications (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES public.profiles (id) ON DELETE CASCADE,
    type       text NOT NULL CHECK (char_length(type) BETWEEN 1 AND 64),
    title      text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 300),
    body       text NOT NULL DEFAULT '' CHECK (char_length(body) <= 4000),
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX notifications_user_id_idx ON public.notifications (user_id);
CREATE INDEX notifications_user_unread_idx
    ON public.notifications (user_id, created_at DESC) WHERE read_at IS NULL;

CREATE TABLE public.audit_logs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id    uuid REFERENCES public.profiles (id) ON DELETE SET NULL,
    action      text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 128),
    target_type text NOT NULL CHECK (char_length(target_type) BETWEEN 1 AND 64),
    target_id   text,
    metadata    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_logs_actor_id_idx ON public.audit_logs (actor_id);
CREATE INDEX audit_logs_target_idx ON public.audit_logs (target_type, target_id);
CREATE INDEX audit_logs_created_at_idx ON public.audit_logs (created_at DESC);

-- GitHub webhook dedupe: insert delivery_id first; a conflict means the
-- delivery was already processed (replay/retry) and must be ignored.
CREATE TABLE public.webhook_deliveries (
    delivery_id text PRIMARY KEY CHECK (char_length(delivery_id) BETWEEN 1 AND 128),
    event       text NOT NULL CHECK (char_length(event) BETWEEN 1 AND 128),
    received_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX webhook_deliveries_received_at_idx
    ON public.webhook_deliveries (received_at);

-- +goose Down
DROP TABLE IF EXISTS public.webhook_deliveries;
DROP TABLE IF EXISTS public.audit_logs;
DROP TABLE IF EXISTS public.notifications;
DROP TABLE IF EXISTS public.project_env_vars;
