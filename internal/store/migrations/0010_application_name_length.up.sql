-- Widen the application name check constraint from 3-255 to 3-256.
-- PostgreSQL rejects regexp repetition counts above 255, so instead of a
-- {3,256} quantifier we check the character set and the length separately.
-- Drop the actual check constraint on applications.name and add the new one.
DO $$
DECLARE
    cname text;
BEGIN
    FOR cname IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'applications'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%name%'
    LOOP
        EXECUTE 'ALTER TABLE applications DROP CONSTRAINT IF EXISTS ' || quote_ident(cname);
    END LOOP;
END $$;

ALTER TABLE applications
    ADD CONSTRAINT applications_name_check
        CHECK (name ~ '^[a-z0-9\-_]+$' AND char_length(name) BETWEEN 3 AND 256);
