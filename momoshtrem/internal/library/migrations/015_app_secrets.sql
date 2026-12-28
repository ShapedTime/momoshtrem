-- Secrets saved in the app (#287; PLAN §5, §6 "The Anthropic key"): the
-- Anthropic API key set in Settings. Each value is an AES-GCM ciphertext
-- under SECRET_KEY (internal/secret), bound to its name. They have a table
-- of their own, apart from app_settings, whose documents the settings
-- routes answer. Idempotent, like 003.
--
-- Reversible by deploying the old binary: nothing else reads this table,
-- and the old binary uses .env's key.
CREATE TABLE IF NOT EXISTS app_secrets (
    name       TEXT PRIMARY KEY,
    value_enc  BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
