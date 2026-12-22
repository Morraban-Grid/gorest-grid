-- +goose Up
CREATE TABLE slots (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    name           text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    capacity       integer NOT NULL CHECK (capacity BETWEEN 1 AND 1000000),
    held           integer NOT NULL DEFAULT 0,
    confirmed      integer NOT NULL DEFAULT 0,
    max_per_client integer NOT NULL DEFAULT 10 CHECK (max_per_client BETWEEN 1 AND 1000000),
    status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    starts_at      timestamptz,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- BR-01: the database itself refuses to oversell.
    CONSTRAINT slots_no_oversell CHECK (held >= 0 AND confirmed >= 0 AND held + confirmed <= capacity)
);

CREATE TABLE holds (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    slot_id    uuid NOT NULL REFERENCES slots (id),
    client_id  text NOT NULL,
    quantity   integer NOT NULL CHECK (quantity > 0),
    status     text NOT NULL DEFAULT 'active'
               CHECK (status IN ('active', 'confirmed', 'released', 'expired')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX holds_active_expiry ON holds (slot_id, expires_at) WHERE status = 'active';
CREATE INDEX holds_slot_client ON holds (slot_id, client_id);

CREATE TABLE reservations (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    -- BR-04: a hold produces at most one reservation.
    hold_id      uuid NOT NULL UNIQUE REFERENCES holds (id),
    slot_id      uuid NOT NULL REFERENCES slots (id),
    client_id    text NOT NULL,
    quantity     integer NOT NULL CHECK (quantity > 0),
    status       text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('confirmed', 'cancelled')),
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    cancelled_at timestamptz
);

CREATE INDEX reservations_slot_client ON reservations (slot_id, client_id);

CREATE TABLE idempotency_keys (
    client_id    text NOT NULL,
    key          text NOT NULL,
    request_hash bytea NOT NULL,
    status_code  integer,
    response     jsonb,
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (client_id, key)
);

CREATE INDEX idempotency_keys_created_at ON idempotency_keys (created_at);

-- +goose Down
DROP TABLE idempotency_keys;
DROP TABLE reservations;
DROP TABLE holds;
DROP TABLE slots;
