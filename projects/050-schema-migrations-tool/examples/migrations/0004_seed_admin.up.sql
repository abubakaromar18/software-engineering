-- Irreversible on purpose: there is no 0004_seed_admin.down.sql, so rolling
-- back past this version is refused instead of silently losing data.
INSERT INTO users (email, display_name) VALUES ('admin@example.test', 'admin');
