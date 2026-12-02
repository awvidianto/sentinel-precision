-- Weekly schedules per host, and the circuit-breaker state on tasks.
CREATE TABLE IF NOT EXISTS host_schedules (
    id           BIGSERIAL PRIMARY KEY,
    host_id      BIGINT NOT NULL UNIQUE REFERENCES company_hosts(id) ON DELETE CASCADE,
    weekday      INTEGER NOT NULL DEFAULT 1 CHECK (weekday BETWEEN 1 AND 7), -- ISO: 1=Mon
    window_start TEXT NOT NULL DEFAULT '01:00',                              -- local HH:MM
    window_end   TEXT NOT NULL DEFAULT '05:00',
    timebox      TEXT NOT NULL DEFAULT '1 sesi',
    rate_rps     INTEGER NOT NULL DEFAULT 10,
    enabled      BOOLEAN NOT NULL DEFAULT true,
    last_run_at  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
DROP TRIGGER IF EXISTS trg_host_schedules_upd ON host_schedules;
CREATE TRIGGER trg_host_schedules_upd BEFORE UPDATE ON host_schedules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Circuit breaker: a paused-by-breaker task carries the attempt number and the
-- moment it may be retried automatically.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS breaker_pauses INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS breaker_resume_at TIMESTAMPTZ;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS breaker_note TEXT NOT NULL DEFAULT '';
