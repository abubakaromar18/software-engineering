-- Users can sign in with a unique, case-insensitive email.
CREATE TABLE users (
    id         INTEGER PRIMARY KEY,
    email      TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    created_at TEXT    NOT NULL DEFAULT (datetime('now'))
);
