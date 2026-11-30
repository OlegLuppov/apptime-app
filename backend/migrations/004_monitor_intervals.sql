DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'monitors'::regclass AND conname = 'monitors_interval_seconds_check') THEN
        ALTER TABLE monitors DROP CONSTRAINT monitors_interval_seconds_check;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'monitors'::regclass AND conname = 'monitors_interval_positive_check') THEN
        ALTER TABLE monitors ADD CONSTRAINT monitors_interval_positive_check CHECK (interval_seconds > 0);
    END IF;
END $$;
