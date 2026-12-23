-- name: ListRemoteHosts :many
SELECT * FROM remote_hosts ORDER BY position, id;

-- name: GetRemoteHost :one
SELECT * FROM remote_hosts WHERE id = ?;

-- name: ListRemoteHostUsers :many
SELECT * FROM remote_host_users ORDER BY host_id, position, id;

-- name: ListRemoteHostClients :many
SELECT * FROM remote_host_clients ORDER BY host_id, position, id;

-- name: DeleteRemoteHostsExcept :exec
DELETE FROM remote_hosts WHERE id NOT IN (sqlc.slice('ids'));

-- name: DeleteAllRemoteHosts :exec
DELETE FROM remote_hosts;

-- name: DeleteRemoteHostUsers :exec
DELETE FROM remote_host_users;

-- name: DeleteRemoteHostClients :exec
DELETE FROM remote_host_clients;

-- name: UpsertRemoteHost :one
INSERT INTO remote_hosts (
    id, position, name, enabled, ssh_host, ssh_port, ssh_user, host_key_algorithm, host_key_fingerprint,
    protocol, inbound_tag, server, port, api_port, log_level, tls_mode, domain, acme_email, ws_path, local_port,
    listen_mode, flow, reality_dest, reality_server_names, reality_private_key, reality_public_key, reality_short_ids,
    reality_fingerprint, direct_sub, direct_suffix, region, display_template, remark, preserved_inbounds
)
VALUES (
    nullif(?, 0), ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT (id) DO UPDATE SET
    position = excluded.position,
    name = excluded.name,
    enabled = excluded.enabled,
    ssh_host = excluded.ssh_host,
    ssh_port = excluded.ssh_port,
    ssh_user = excluded.ssh_user,
    host_key_algorithm = excluded.host_key_algorithm,
    host_key_fingerprint = excluded.host_key_fingerprint,
    protocol = excluded.protocol,
    inbound_tag = excluded.inbound_tag,
    server = excluded.server,
    port = excluded.port,
    api_port = excluded.api_port,
    log_level = excluded.log_level,
    tls_mode = excluded.tls_mode,
    domain = excluded.domain,
    acme_email = excluded.acme_email,
    ws_path = excluded.ws_path,
    local_port = excluded.local_port,
    listen_mode = excluded.listen_mode,
    flow = excluded.flow,
    reality_dest = excluded.reality_dest,
    reality_server_names = excluded.reality_server_names,
    reality_private_key = excluded.reality_private_key,
    reality_public_key = excluded.reality_public_key,
    reality_short_ids = excluded.reality_short_ids,
    reality_fingerprint = excluded.reality_fingerprint,
    direct_sub = excluded.direct_sub,
    direct_suffix = excluded.direct_suffix,
    region = excluded.region,
    display_template = excluded.display_template,
    remark = excluded.remark,
    preserved_inbounds = excluded.preserved_inbounds
RETURNING id;

-- name: InsertRemoteHostUser :one
INSERT INTO remote_host_users (id, host_id, position, user_id, profile_id, remark, display_template, tag)
VALUES (nullif(?, 0), ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: InsertRemoteHostClient :one
INSERT INTO remote_host_clients (id, host_id, position, email, uuid, enabled, note)
VALUES (nullif(?, 0), ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateRemoteHostInspectState :exec
UPDATE remote_hosts
SET last_inspect_at = ?, last_inspect_error = ?, last_inspect_json = ?
WHERE id = ?;

-- name: UpdateRemoteHostApplyState :exec
UPDATE remote_hosts
SET last_apply_at = ?, last_apply_error = ?, applied_hash = ?
WHERE id = ?;
