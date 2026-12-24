-- name: ListProviders :many
SELECT * FROM providers ORDER BY position, id;

-- name: DeleteProvidersExcept :exec
DELETE FROM providers WHERE id NOT IN (sqlc.slice('ids'));

-- name: DeleteAllProviders :exec
DELETE FROM providers;

-- name: ParkProviderName :exec
UPDATE providers SET name = '__swap_' || id WHERE id = ?;

-- name: UpsertProvider :one
INSERT INTO providers (id, position, name, config)
VALUES (nullif(?, 0), ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET position = excluded.position, name = excluded.name, config = excluded.config
RETURNING id;

-- name: ListStackProviders :many
SELECT * FROM stack_providers ORDER BY stack_id, position, provider_id;

-- name: DeleteStackProviders :exec
DELETE FROM stack_providers;

-- name: InsertStackProvider :exec
INSERT INTO stack_providers (stack_id, position, provider_id)
VALUES (?, ?, ?);

-- name: ListMihomoProviderState :many
SELECT * FROM mihomo_provider_state;

-- name: PutMihomoProviderState :exec
INSERT INTO mihomo_provider_state (stack_id, provider_id, config_hash, last_attempt_at, last_success_at, last_error)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(stack_id, provider_id) DO UPDATE SET config_hash = excluded.config_hash,
    last_attempt_at = excluded.last_attempt_at, last_success_at = excluded.last_success_at, last_error = excluded.last_error;
