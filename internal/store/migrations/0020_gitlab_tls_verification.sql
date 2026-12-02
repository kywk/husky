ALTER TABLE connections
    ADD COLUMN skip_tls_verify boolean NOT NULL DEFAULT false;
