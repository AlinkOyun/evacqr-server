-- Этап 3: показания датчиков, устройства, симуляция пожара, расчёты маршрутов.

ALTER TABLE sensors
    ADD COLUMN last_temperature DOUBLE PRECISION,
    ADD COLUMN last_smoke       DOUBLE PRECISION,
    ADD COLUMN last_flame       DOUBLE PRECISION,
    ADD COLUMN last_source      TEXT;

CREATE TABLE sensor_readings (
    id          BIGSERIAL PRIMARY KEY,
    sensor_id   BIGINT           NOT NULL REFERENCES sensors (id) ON DELETE CASCADE,
    temperature DOUBLE PRECISION,
    smoke       DOUBLE PRECISION,
    flame       DOUBLE PRECISION,
    source      TEXT             NOT NULL,
    created_at  TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX sensor_readings_sensor_idx  ON sensor_readings (sensor_id, created_at DESC);
CREATE INDEX sensor_readings_created_idx ON sensor_readings (created_at);

-- Устройство привязано к одному датчику и аутентифицируется собственным токеном.
CREATE TABLE devices (
    id          BIGSERIAL PRIMARY KEY,
    device_id   TEXT        NOT NULL UNIQUE,
    kind        TEXT        NOT NULL DEFAULT 'sensor' CHECK (kind IN ('sensor')),
    sensor_id   BIGINT      NOT NULL UNIQUE REFERENCES sensors (id) ON DELETE CASCADE,
    is_active   BOOLEAN     NOT NULL DEFAULT TRUE,
    allowed_ops TEXT[]      NOT NULL DEFAULT '{readings,status}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- В БД хранится только SHA-256 токена; сам токен показывается один раз при выдаче.
CREATE TABLE device_credentials (
    id           BIGSERIAL PRIMARY KEY,
    device_pk    BIGINT      NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    token_hash   TEXT        NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at   TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ
);
CREATE INDEX device_credentials_device_idx ON device_credentials (device_pk);

CREATE TABLE simulation_sessions (
    id          BIGSERIAL PRIMARY KEY,
    building_id BIGINT      NOT NULL REFERENCES buildings (id) ON DELETE CASCADE,
    params      JSONB       NOT NULL,
    status      TEXT        NOT NULL CHECK (status IN ('running', 'paused', 'stopped', 'aborted')),
    created_by  BIGINT REFERENCES users (id) ON DELETE SET NULL,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ
);

CREATE TABLE simulation_events (
    id         BIGSERIAL PRIMARY KEY,
    session_id BIGINT           NOT NULL REFERENCES simulation_sessions (id) ON DELETE CASCADE,
    sim_time   DOUBLE PRECISION NOT NULL,
    kind       TEXT             NOT NULL,
    detail     JSONB            NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX simulation_events_session_idx ON simulation_events (session_id, id);

-- Журнал расчётов маршрутов. Алгоритм создаёт только демонстрационные маршруты.
CREATE TABLE route_calculations (
    id          BIGSERIAL PRIMARY KEY,
    session_id  BIGINT REFERENCES simulation_sessions (id) ON DELETE SET NULL,
    qr_point_id BIGINT REFERENCES qr_points (id) ON DELETE SET NULL,
    route_type  TEXT             NOT NULL DEFAULT 'demonstration' CHECK (route_type = 'demonstration'),
    found       BOOLEAN          NOT NULL,
    cost        DOUBLE PRECISION,
    path        JSONB            NOT NULL DEFAULT '[]',
    created_at  TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX route_calculations_session_idx ON route_calculations (session_id);

-- Подтверждённые маршруты. Заполняются только вручную на основании утверждённой
-- документации пожарной безопасности и никогда — алгоритмом. Пока не используется.
CREATE TABLE evacuation_routes (
    id           BIGSERIAL PRIMARY KEY,
    floor_id     BIGINT      NOT NULL REFERENCES floors (id) ON DELETE CASCADE,
    name         TEXT        NOT NULL,
    route_type   TEXT        NOT NULL DEFAULT 'confirmed' CHECK (route_type = 'confirmed'),
    path         JSONB       NOT NULL,
    document_ref TEXT        NOT NULL,
    approved_by  TEXT        NOT NULL,
    approved_at  TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
