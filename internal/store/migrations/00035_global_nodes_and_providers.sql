-- +goose Up
CREATE TABLE standalone_nodes (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    position INTEGER NOT NULL DEFAULT 0,
    name     TEXT    NOT NULL UNIQUE,
    config   TEXT    NOT NULL
);

ALTER TABLE mihomo_upstreams ADD COLUMN ref_node_id INTEGER REFERENCES standalone_nodes (id) ON DELETE SET NULL;

INSERT INTO standalone_nodes (id, position, name, config)
SELECT
    u.id,
    row_number() OVER (ORDER BY u.stack_id, u.position, u.id) - 1,
    CASE
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_upstreams u2
            WHERE u2.type = 'raw' AND u2.name = u.name AND u2.id < u.id
        ) THEN u.name
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_upstreams u3
            WHERE u3.type = 'raw' AND u3.name = s.name || '-' || u.name
        ) AND NOT EXISTS (
            SELECT 1 FROM mihomo_upstreams u4
            JOIN stacks s4 ON s4.id = u4.stack_id
            WHERE u4.type = 'raw' AND u4.id < u.id
              AND EXISTS (SELECT 1 FROM mihomo_upstreams u5 WHERE u5.type = 'raw' AND u5.name = u4.name AND u5.id < u4.id)
              AND (s4.name || '-' || u4.name) = (s.name || '-' || u.name)
        ) THEN s.name || '-' || u.name
        ELSE 'uid-' || u.id || '-' || u.name
    END,
    u.raw_config
FROM mihomo_upstreams u
JOIN stacks s ON s.id = u.stack_id
WHERE u.type = 'raw'
ORDER BY u.stack_id, u.position, u.id;

UPDATE mihomo_upstreams
SET type = 'node', ref_node_id = id, raw_config = ''
WHERE type = 'raw';

CREATE TABLE providers (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    position INTEGER NOT NULL DEFAULT 0,
    name     TEXT    NOT NULL UNIQUE,
    config   TEXT    NOT NULL
);

CREATE TABLE stack_providers (
    stack_id    INTEGER NOT NULL REFERENCES stacks (id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    provider_id INTEGER NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    PRIMARY KEY (stack_id, provider_id)
);

INSERT INTO providers (id, position, name, config)
SELECT
    mp.id,
    row_number() OVER (ORDER BY mp.stack_id, mp.position, mp.id) - 1,
    CASE
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp2
            WHERE json_extract(mp2.config, '$.name') = json_extract(mp.config, '$.name') AND mp2.id < mp.id
        ) THEN json_extract(mp.config, '$.name')
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp3
            WHERE json_extract(mp3.config, '$.name') = s.name || '-' || json_extract(mp.config, '$.name')
        ) AND NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp4
            JOIN stacks s4 ON s4.id = mp4.stack_id
            WHERE mp4.id < mp.id
              AND EXISTS (
                  SELECT 1 FROM mihomo_providers mp5
                  WHERE json_extract(mp5.config, '$.name') = json_extract(mp4.config, '$.name') AND mp5.id < mp4.id
              )
              AND (s4.name || '-' || json_extract(mp4.config, '$.name')) = (s.name || '-' || json_extract(mp.config, '$.name'))
        ) THEN s.name || '-' || json_extract(mp.config, '$.name')
        ELSE 'uid-' || mp.id || '-' || json_extract(mp.config, '$.name')
    END,
    CASE
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp2
            WHERE json_extract(mp2.config, '$.name') = json_extract(mp.config, '$.name') AND mp2.id < mp.id
        ) THEN mp.config
        WHEN NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp3
            WHERE json_extract(mp3.config, '$.name') = s.name || '-' || json_extract(mp.config, '$.name')
        ) AND NOT EXISTS (
            SELECT 1 FROM mihomo_providers mp4
            JOIN stacks s4 ON s4.id = mp4.stack_id
            WHERE mp4.id < mp.id
              AND EXISTS (
                  SELECT 1 FROM mihomo_providers mp5
                  WHERE json_extract(mp5.config, '$.name') = json_extract(mp4.config, '$.name') AND mp5.id < mp4.id
              )
              AND (s4.name || '-' || json_extract(mp4.config, '$.name')) = (s.name || '-' || json_extract(mp.config, '$.name'))
        ) THEN json_set(mp.config, '$.name', s.name || '-' || json_extract(mp.config, '$.name'))
        ELSE json_set(mp.config, '$.name', 'uid-' || mp.id || '-' || json_extract(mp.config, '$.name'))
    END
FROM mihomo_providers mp
JOIN stacks s ON s.id = mp.stack_id
ORDER BY mp.stack_id, mp.position, mp.id;

UPDATE mihomo_groups
SET provider_use = COALESCE(
    (
        SELECT json_group_array(COALESCE(
            (
                SELECT p.name
                FROM mihomo_providers mp
                JOIN providers p ON p.id = mp.id
                WHERE mp.stack_id = mihomo_groups.stack_id
                  AND json_extract(mp.config, '$.name') = je.value
                LIMIT 1
            ),
            je.value
        ))
        FROM json_each(mihomo_groups.provider_use) je
    ),
    '[]'
)
WHERE EXISTS (
    SELECT 1
    FROM mihomo_providers mp
    JOIN providers p ON p.id = mp.id
    WHERE mp.stack_id = mihomo_groups.stack_id
      AND p.name != json_extract(mp.config, '$.name')
);

INSERT INTO stack_providers (stack_id, position, provider_id)
SELECT stack_id, position, id
FROM mihomo_providers
ORDER BY stack_id, position, id;

CREATE TABLE mihomo_provider_state_v2 (
    stack_id        INTEGER NOT NULL REFERENCES stacks (id) ON DELETE CASCADE,
    provider_id     INTEGER NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    config_hash     TEXT    NOT NULL DEFAULT '',
    last_attempt_at INTEGER NOT NULL DEFAULT 0,
    last_success_at INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (stack_id, provider_id)
);

INSERT INTO mihomo_provider_state_v2 (stack_id, provider_id, config_hash, last_attempt_at, last_success_at, last_error)
SELECT mp.stack_id, s.provider_id, s.config_hash, s.last_attempt_at, s.last_success_at, s.last_error
FROM mihomo_provider_state s
JOIN mihomo_providers mp ON mp.id = s.provider_id;

DROP TABLE mihomo_provider_state;
ALTER TABLE mihomo_provider_state_v2 RENAME TO mihomo_provider_state;
DROP TABLE mihomo_providers;

-- +goose Down
CREATE TABLE mihomo_providers (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    stack_id INTEGER NOT NULL REFERENCES stacks (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    config   TEXT    NOT NULL
);

INSERT INTO mihomo_providers (stack_id, position, config)
SELECT sp.stack_id, sp.position, p.config
FROM stack_providers sp
JOIN providers p ON p.id = sp.provider_id
ORDER BY sp.stack_id, sp.position, sp.provider_id;

CREATE TABLE mihomo_provider_state_v1 (
    provider_id     INTEGER PRIMARY KEY REFERENCES mihomo_providers (id) ON DELETE CASCADE,
    config_hash     TEXT    NOT NULL DEFAULT '',
    last_attempt_at INTEGER NOT NULL DEFAULT 0,
    last_success_at INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT    NOT NULL DEFAULT ''
);

DROP TABLE mihomo_provider_state;
ALTER TABLE mihomo_provider_state_v1 RENAME TO mihomo_provider_state;
DROP TABLE stack_providers;
DROP TABLE providers;

UPDATE mihomo_upstreams
SET type = 'raw',
    raw_config = COALESCE((SELECT sn.config FROM standalone_nodes sn WHERE sn.id = mihomo_upstreams.ref_node_id), ''),
    ref_node_id = NULL
WHERE type = 'node';

ALTER TABLE mihomo_upstreams DROP COLUMN ref_node_id;
DROP TABLE standalone_nodes;
