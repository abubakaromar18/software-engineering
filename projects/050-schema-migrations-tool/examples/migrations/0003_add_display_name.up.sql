ALTER TABLE users ADD COLUMN display_name TEXT;

-- Backfill from the local part of the email. The ';' inside the string
-- literal below must not be mistaken for a statement terminator.
UPDATE users
SET display_name = substr(email, 1, instr(email, '@') - 1)
WHERE display_name IS NULL AND email NOT LIKE '%;%';
