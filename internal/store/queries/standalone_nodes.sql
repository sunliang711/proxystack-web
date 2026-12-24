-- name: ListStandaloneNodes :many
SELECT * FROM standalone_nodes ORDER BY position, id;

-- name: DeleteStandaloneNodesExcept :exec
DELETE FROM standalone_nodes WHERE id NOT IN (sqlc.slice('ids'));

-- name: DeleteAllStandaloneNodes :exec
DELETE FROM standalone_nodes;

-- name: ParkStandaloneNodeName :exec
UPDATE standalone_nodes SET name = '__swap_' || id WHERE id = ?;

-- name: UpsertStandaloneNode :one
INSERT INTO standalone_nodes (id, position, name, config)
VALUES (nullif(?, 0), ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET position = excluded.position, name = excluded.name, config = excluded.config
RETURNING id;
