-- Этап 1: пользователи, роли, сессии, здания, этажи, планы, QR-точки.

CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    username      TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    is_active     BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT users_username_len CHECK (char_length(username) BETWEEN 3 AND 64)
);
CREATE UNIQUE INDEX users_username_lower_idx ON users (lower(username));

CREATE TABLE roles (
    id   SMALLSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);
INSERT INTO roles (name) VALUES ('admin'), ('firefighter');

CREATE TABLE user_roles (
    user_id BIGINT   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_id SMALLINT NOT NULL REFERENCES roles (id) ON DELETE RESTRICT,
    PRIMARY KEY (user_id, role_id)
);

-- id сессии — SHA-256 от токена из cookie; сам токен в БД не хранится.
CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    user_id    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    csrf_token TEXT        NOT NULL,
    user_agent TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX sessions_user_idx    ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE buildings (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT        NOT NULL CHECK (char_length(btrim(name)) > 0),
    address     TEXT        NOT NULL DEFAULT '',
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE floors (
    id          BIGSERIAL PRIMARY KEY,
    building_id BIGINT           NOT NULL REFERENCES buildings (id) ON DELETE RESTRICT,
    number      INTEGER          NOT NULL,
    name        TEXT             NOT NULL DEFAULT '',
    plan_width  DOUBLE PRECISION NOT NULL CHECK (plan_width  > 0),
    plan_height DOUBLE PRECISION NOT NULL CHECK (plan_height > 0),
    created_at  TIMESTAMPTZ      NOT NULL DEFAULT now(),
    UNIQUE (building_id, number)
);

-- Текущий план этажа (один на этаж).
CREATE TABLE floor_plans (
    id            BIGSERIAL PRIMARY KEY,
    floor_id      BIGINT      NOT NULL UNIQUE REFERENCES floors (id) ON DELETE CASCADE,
    version       INTEGER     NOT NULL,
    storage_path  TEXT        NOT NULL,
    original_name TEXT        NOT NULL DEFAULT '',
    size_bytes    BIGINT      NOT NULL,
    sha256        TEXT        NOT NULL,
    uploaded_by   BIGINT REFERENCES users (id) ON DELETE SET NULL,
    uploaded_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- История всех загруженных версий.
CREATE TABLE floor_plan_versions (
    id            BIGSERIAL PRIMARY KEY,
    floor_id      BIGINT      NOT NULL REFERENCES floors (id) ON DELETE CASCADE,
    version       INTEGER     NOT NULL,
    storage_path  TEXT        NOT NULL,
    original_name TEXT        NOT NULL DEFAULT '',
    size_bytes    BIGINT      NOT NULL,
    sha256        TEXT        NOT NULL,
    uploaded_by   BIGINT REFERENCES users (id) ON DELETE SET NULL,
    uploaded_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (floor_id, version)
);

-- Координаты x, y — в системе координат SVG-плана (от левого верхнего угла viewBox).
CREATE TABLE qr_points (
    id          BIGSERIAL PRIMARY KEY,
    floor_id    BIGINT           NOT NULL REFERENCES floors (id) ON DELETE RESTRICT,
    token       TEXT             NOT NULL UNIQUE,
    name        TEXT             NOT NULL DEFAULT '',
    description TEXT             NOT NULL DEFAULT '',
    x           DOUBLE PRECISION NOT NULL CHECK (x >= 0),
    y           DOUBLE PRECISION NOT NULL CHECK (y >= 0),
    is_active   BOOLEAN          NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX qr_points_floor_idx ON qr_points (floor_id);
