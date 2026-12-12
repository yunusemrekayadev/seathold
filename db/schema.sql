CREATE TABLE IF NOT EXISTS showing (
    id text PRIMARY KEY,
    starts_at timestamptz NOT NULL,
    auditorium text NOT NULL,
    revision bigint NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS seat_hold (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    showing_id text NOT NULL REFERENCES showing(id),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    seat_ids text[] NOT NULL CHECK (cardinality(seat_ids) BETWEEN 1 AND 6),
    total_minor integer NOT NULL CHECK (total_minor > 0),
    expires_at timestamptz NOT NULL,
    phase text NOT NULL DEFAULT 'held' CHECK (phase IN ('held', 'expired', 'released', 'confirmed')),
    reference text UNIQUE,
    CHECK ((phase = 'confirmed') = (reference IS NOT NULL)),
    UNIQUE (showing_id, id)
);

CREATE TABLE IF NOT EXISTS showing_seat (
    showing_id text NOT NULL REFERENCES showing(id),
    id text NOT NULL,
    row_label text NOT NULL,
    number integer NOT NULL CHECK (number BETWEEN 1 AND 12),
    price_minor integer NOT NULL CHECK (price_minor > 0),
    reserved boolean NOT NULL DEFAULT false,
    accessible boolean NOT NULL DEFAULT false,
    hold_id bigint,
    PRIMARY KEY (showing_id, id),
    UNIQUE (showing_id, row_label, number),
    FOREIGN KEY (showing_id, hold_id) REFERENCES seat_hold(showing_id, id),
    CHECK (NOT reserved OR hold_id IS NULL)
);

CREATE INDEX IF NOT EXISTS open_holds_by_expiry
    ON seat_hold (showing_id, expires_at) WHERE phase = 'held';

CREATE INDEX IF NOT EXISTS seats_by_hold
    ON showing_seat (showing_id, hold_id) WHERE hold_id IS NOT NULL;
