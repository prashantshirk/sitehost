-- +goose Up
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS avatar_url text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE profiles DROP COLUMN IF EXISTS avatar_url;
