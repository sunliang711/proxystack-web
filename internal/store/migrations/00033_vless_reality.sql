-- +goose Up
ALTER TABLE inbounds ADD COLUMN flow TEXT NOT NULL DEFAULT '';
ALTER TABLE inbounds ADD COLUMN security TEXT NOT NULL DEFAULT '';
ALTER TABLE inbounds ADD COLUMN reality_dest TEXT NOT NULL DEFAULT '';
ALTER TABLE inbounds ADD COLUMN reality_server_names TEXT NOT NULL DEFAULT '[]';
ALTER TABLE inbounds ADD COLUMN reality_private_key TEXT NOT NULL DEFAULT '';
ALTER TABLE inbounds ADD COLUMN reality_public_key TEXT NOT NULL DEFAULT '';
ALTER TABLE inbounds ADD COLUMN reality_short_ids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE inbounds ADD COLUMN reality_fingerprint TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE inbounds DROP COLUMN reality_fingerprint;
ALTER TABLE inbounds DROP COLUMN reality_short_ids;
ALTER TABLE inbounds DROP COLUMN reality_public_key;
ALTER TABLE inbounds DROP COLUMN reality_private_key;
ALTER TABLE inbounds DROP COLUMN reality_server_names;
ALTER TABLE inbounds DROP COLUMN reality_dest;
ALTER TABLE inbounds DROP COLUMN security;
ALTER TABLE inbounds DROP COLUMN flow;
