-- Portal admin accounts. The operator credential itself stays in settings
-- (auth.password_hash) so /setup, change-password, and reset-password.sh keep
-- working; this table holds the additional, restricted accounts.
CREATE TABLE IF NOT EXISTS users (
    id            BIGSERIAL PRIMARY KEY,
    username      TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    -- operator: full console. admin: portal only (see adminAllowedPaths).
    role          TEXT NOT NULL DEFAULT 'admin' CHECK (role IN ('operator','admin')),
    disabled      BOOLEAN NOT NULL DEFAULT false,
    -- token_version invalidates every issued token for this account when its
    -- password changes or the account is disabled (the jwt carries it as "ver").
    token_version BIGINT NOT NULL DEFAULT 0,
    created_by    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_username_lower ON users(lower(username));
CREATE INDEX IF NOT EXISTS idx_users_created ON users(created_at DESC);
DROP TRIGGER IF EXISTS trg_users_upd ON users;
CREATE TRIGGER trg_users_upd BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
