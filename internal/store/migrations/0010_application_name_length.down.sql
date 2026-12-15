-- Restore the original application name check constraint 3-255.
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
        CHECK (name ~ '^[a-z0-9\-_]{3,255}$');
