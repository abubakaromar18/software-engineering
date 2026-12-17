-- Everything lives in its own schema, so the lab never touches other tables in the database.
CREATE SCHEMA IF NOT EXISTS isolation_lab;

CREATE TABLE IF NOT EXISTS isolation_lab.accounts (
    id      int    PRIMARY KEY,
    owner   text   NOT NULL,
    balance bigint NOT NULL CHECK (balance >= 0),
    version int    NOT NULL DEFAULT 1
);

-- Invariant the application must keep: at least one doctor is on call.
-- It spans several rows, so no CHECK constraint can express it.
CREATE TABLE IF NOT EXISTS isolation_lab.doctors (
    name    text    PRIMARY KEY,
    on_call boolean NOT NULL
);

CREATE TABLE IF NOT EXISTS isolation_lab.rooms (
    id   int  PRIMARY KEY,
    name text NOT NULL
);

-- Invariant the application must keep: bookings of one room never overlap.
CREATE TABLE IF NOT EXISTS isolation_lab.bookings (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    room_id    int  NOT NULL REFERENCES isolation_lab.rooms (id),
    start_hour int  NOT NULL,
    end_hour   int  NOT NULL,
    booked_by  text NOT NULL,
    CHECK (start_hour < end_hour)
);

-- Same table, but the database keeps the invariant. Wrapping room_id in a one-element range
-- lets the built-in GiST range operators compare it, so the btree_gist extension is not needed.
CREATE TABLE IF NOT EXISTS isolation_lab.guarded_bookings (
    LIKE isolation_lab.bookings INCLUDING ALL,
    CONSTRAINT no_overlapping_bookings EXCLUDE USING gist (
        int4range(room_id, room_id, '[]') WITH &&,
        int4range(start_hour, end_hour)   WITH &&
    )
);
