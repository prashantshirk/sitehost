-- +goose Up
CREATE TABLE public.profiles (
    id             uuid PRIMARY KEY REFERENCES auth.users (id) ON DELETE CASCADE,
    email          text NOT NULL UNIQUE,
    name           text NOT NULL DEFAULT '',
    role           text NOT NULL DEFAULT 'user'
                   CHECK (role IN ('user', 'admin')),
    email_verified boolean NOT NULL DEFAULT false,
    suspended_at   timestamptz,
    deleted_at     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CHECK (email = lower(email)),
    CHECK (char_length(email) BETWEEN 3 AND 320),
    CHECK (char_length(name) <= 200)
);

CREATE INDEX profiles_role_idx ON public.profiles (role) WHERE role = 'admin';

CREATE TRIGGER profiles_set_updated_at
    BEFORE UPDATE ON public.profiles
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS public.profiles;
