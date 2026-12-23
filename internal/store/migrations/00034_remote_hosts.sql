-- +goose Up
CREATE TABLE remote_hosts (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    position             INTEGER NOT NULL DEFAULT 0,
    name                 TEXT    NOT NULL UNIQUE,
    enabled              INTEGER NOT NULL DEFAULT 1,
    ssh_host             TEXT    NOT NULL,
    ssh_port             INTEGER NOT NULL DEFAULT 22,
    ssh_user             TEXT    NOT NULL DEFAULT 'root',
    host_key_algorithm   TEXT    NOT NULL,
    host_key_fingerprint TEXT    NOT NULL,
    protocol             TEXT    NOT NULL DEFAULT 'vless',
    inbound_tag          TEXT    NOT NULL DEFAULT '',
    server               TEXT    NOT NULL DEFAULT '',
    port                 INTEGER NOT NULL DEFAULT 443,
    api_port             INTEGER NOT NULL DEFAULT 18080,
    log_level            TEXT    NOT NULL DEFAULT 'warning',
    tls_mode             TEXT    NOT NULL DEFAULT 'nginx',
    domain               TEXT    NOT NULL DEFAULT '',
    acme_email           TEXT    NOT NULL DEFAULT '',
    ws_path              TEXT    NOT NULL DEFAULT '/vmess-websocket',
    local_port           INTEGER NOT NULL DEFAULT 10086,
    listen_mode          TEXT    NOT NULL DEFAULT 'dual',
    flow                 TEXT    NOT NULL DEFAULT 'xtls-rprx-vision',
    reality_dest         TEXT    NOT NULL DEFAULT 'www.microsoft.com:443',
    reality_server_names TEXT    NOT NULL DEFAULT '["www.microsoft.com"]',
    reality_private_key  TEXT    NOT NULL DEFAULT '',
    reality_public_key   TEXT    NOT NULL DEFAULT '',
    reality_short_ids    TEXT    NOT NULL DEFAULT '[]',
    reality_fingerprint  TEXT    NOT NULL DEFAULT 'chrome',
    direct_sub           INTEGER NOT NULL DEFAULT 0,
    direct_suffix        TEXT    NOT NULL DEFAULT '',
    region               TEXT    NOT NULL DEFAULT '',
    display_template     TEXT    NOT NULL DEFAULT '',
    remark               TEXT    NOT NULL DEFAULT '',
    preserved_inbounds   TEXT    NOT NULL DEFAULT '[]',
    last_inspect_at      INTEGER NOT NULL DEFAULT 0,
    last_inspect_error   TEXT    NOT NULL DEFAULT '',
    last_inspect_json    TEXT    NOT NULL DEFAULT '',
    last_apply_at        INTEGER NOT NULL DEFAULT 0,
    last_apply_error     TEXT    NOT NULL DEFAULT '',
    applied_hash         TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE remote_host_users (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id          INTEGER NOT NULL REFERENCES remote_hosts (id) ON DELETE CASCADE,
    position         INTEGER NOT NULL,
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    profile_id       INTEGER REFERENCES user_profiles (id) ON DELETE CASCADE,
    remark           TEXT    NOT NULL DEFAULT '',
    display_template TEXT    NOT NULL DEFAULT '',
    tag              TEXT    NOT NULL DEFAULT '',
    UNIQUE (host_id, user_id)
);

CREATE TABLE remote_host_clients (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id  INTEGER NOT NULL REFERENCES remote_hosts (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    email    TEXT    NOT NULL,
    uuid     TEXT    NOT NULL,
    enabled  INTEGER NOT NULL DEFAULT 1,
    note     TEXT    NOT NULL DEFAULT '',
    UNIQUE (host_id, email),
    UNIQUE (host_id, uuid)
);

ALTER TABLE mihomo_upstreams ADD COLUMN ref_remote_host_id INTEGER REFERENCES remote_hosts (id) ON DELETE SET NULL;
ALTER TABLE mihomo_upstreams ADD COLUMN ref_remote_client_email TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE mihomo_upstreams DROP COLUMN ref_remote_client_email;
ALTER TABLE mihomo_upstreams DROP COLUMN ref_remote_host_id;
DROP TABLE remote_host_clients;
DROP TABLE remote_host_users;
DROP TABLE remote_hosts;
