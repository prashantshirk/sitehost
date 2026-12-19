-- =====================================================================
-- LOCAL DEVELOPMENT SEED ONLY — synthetic data, no real users/secrets.
-- NEVER run against Supabase production or any shared database.
-- Guard: aborts unless the database name contains 'local' or 'dev',
-- or the session sets platform.allow_seed = 'yes' explicitly.
-- Run manually after migrations, e.g.:
--   psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f database/seed.sql
-- =====================================================================

DO $$
BEGIN
    IF current_database() !~* '(local|dev)'
       AND coalesce(current_setting('platform.allow_seed', true), '') <> 'yes' THEN
        RAISE EXCEPTION
            'seed.sql is local-dev only: database "%" does not look local/dev. '
            'Set platform.allow_seed=yes only on a disposable local database.',
            current_database();
    END IF;
END
$$;

BEGIN;

-- Fixed UUIDs so local dev logins / fixtures are stable across reseeds.
INSERT INTO auth.users (id, email) VALUES
    ('11111111-1111-1111-1111-111111111111', 'dev-user@example.local'),
    ('22222222-2222-2222-2222-222222222222', 'dev-admin@example.local')
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.profiles (id, email, name, role, email_verified) VALUES
    ('11111111-1111-1111-1111-111111111111', 'dev-user@example.local',  'Dev User',  'user',  true),
    ('22222222-2222-2222-2222-222222222222', 'dev-admin@example.local', 'Dev Admin', 'admin', true)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.projects (id, owner_id, name, slug, framework, spa_fallback, status) VALUES
    ('33333333-3333-3333-3333-333333333333',
     '11111111-1111-1111-1111-111111111111',
     'Dev Demo Site', 'dev-demo', 'plain', false, 'active')
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.notifications (user_id, type, title, body) VALUES
    ('11111111-1111-1111-1111-111111111111', 'welcome',
     'Welcome (local seed)', 'Synthetic local-development notification.');

COMMIT;
