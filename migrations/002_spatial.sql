-- Этап 2: пространственная модель здания. Координаты — в системе SVG плана этажа.

CREATE TABLE sensors (
    id              BIGSERIAL PRIMARY KEY,
    floor_id        BIGINT           NOT NULL REFERENCES floors (id) ON DELETE RESTRICT,
    name            TEXT             NOT NULL DEFAULT '',
    type            TEXT             NOT NULL CHECK (type IN ('smoke', 'heat', 'flame', 'co', 'combined', 'other')),
    x               DOUBLE PRECISION NOT NULL CHECK (x >= 0),
    y               DOUBLE PRECISION NOT NULL CHECK (y >= 0),
    -- Условный радиус визуализации; НЕ дальность обнаружения оборудования.
    radius          DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (radius >= 0),
    state           TEXT             NOT NULL DEFAULT 'normal' CHECK (state IN ('normal', 'warning', 'alarm', 'fault')),
    device_id       TEXT UNIQUE,
    last_value      DOUBLE PRECISION,
    last_reading_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX sensors_floor_idx ON sensors (floor_id);

CREATE TABLE cameras (
    id         BIGSERIAL PRIMARY KEY,
    floor_id   BIGINT           NOT NULL REFERENCES floors (id) ON DELETE RESTRICT,
    name       TEXT             NOT NULL DEFAULT '',
    x          DOUBLE PRECISION NOT NULL CHECK (x >= 0),
    y          DOUBLE PRECISION NOT NULL CHECK (y >= 0),
    -- Направление обзора в градусах по часовой стрелке от «вверх» плана.
    direction  DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (direction >= 0 AND direction < 360),
    fov        DOUBLE PRECISION NOT NULL DEFAULT 90 CHECK (fov > 0 AND fov <= 360),
    status     TEXT             NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive', 'fault')),
    device_id  TEXT UNIQUE,
    created_at TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX cameras_floor_idx ON cameras (floor_id);

CREATE TABLE navigation_nodes (
    id         BIGSERIAL PRIMARY KEY,
    floor_id   BIGINT           NOT NULL REFERENCES floors (id) ON DELETE RESTRICT,
    name       TEXT             NOT NULL DEFAULT '',
    x          DOUBLE PRECISION NOT NULL CHECK (x >= 0),
    y          DOUBLE PRECISION NOT NULL CHECK (y >= 0),
    type       TEXT             NOT NULL DEFAULT 'junction' CHECK (type IN ('junction', 'door', 'exit', 'stairs')),
    created_at TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX navigation_nodes_floor_idx ON navigation_nodes (floor_id);

-- Ребро неориентированное (проходимо в обе стороны). Ребро между узлами разных
-- этажей — переход (лестница); его длина задаётся вручную.
CREATE TABLE navigation_edges (
    id           BIGSERIAL PRIMARY KEY,
    from_node_id BIGINT           NOT NULL REFERENCES navigation_nodes (id) ON DELETE CASCADE,
    to_node_id   BIGINT           NOT NULL REFERENCES navigation_nodes (id) ON DELETE CASCADE,
    length       DOUBLE PRECISION NOT NULL CHECK (length > 0),
    width        DOUBLE PRECISION NOT NULL DEFAULT 1.2 CHECK (width > 0),
    base_weight  DOUBLE PRECISION NOT NULL CHECK (base_weight >= 0),
    state        TEXT             NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'congested', 'blocked')),
    created_at   TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ      NOT NULL DEFAULT now(),
    CHECK (from_node_id <> to_node_id)
);
CREATE UNIQUE INDEX navigation_edges_pair_idx ON navigation_edges (LEAST(from_node_id, to_node_id), GREATEST(from_node_id, to_node_id));
CREATE INDEX navigation_edges_to_idx ON navigation_edges (to_node_id);

-- geometry: {"type":"polygon","points":[[x,y],...]} в координатах плана.
CREATE TABLE hazard_zones (
    id          BIGSERIAL PRIMARY KEY,
    floor_id    BIGINT      NOT NULL REFERENCES floors (id) ON DELETE RESTRICT,
    geometry    JSONB       NOT NULL,
    hazard_type TEXT        NOT NULL CHECK (hazard_type IN ('fire', 'smoke', 'blocked', 'chemical', 'other')),
    level       SMALLINT    NOT NULL CHECK (level BETWEEN 1 AND 4),
    source      TEXT        NOT NULL DEFAULT 'admin' CHECK (source IN ('admin', 'sensor', 'camera', 'firefighter', 'visitor', 'simulation')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX hazard_zones_floor_idx ON hazard_zones (floor_id);
