-- Portal: a company is a client, carries the profile the prompt template needs,
-- and owns an explicit host inventory (no wildcards). The monthly quota is soft:
-- it is counted, not enforced, so the admin can still replace a host mid-month.
ALTER TABLE companies ADD COLUMN IF NOT EXISTS is_client     BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE companies ADD COLUMN IF NOT EXISTS industry      TEXT NOT NULL DEFAULT '';
ALTER TABLE companies ADD COLUMN IF NOT EXISTS region        TEXT NOT NULL DEFAULT '';
ALTER TABLE companies ADD COLUMN IF NOT EXISTS scale         TEXT NOT NULL DEFAULT '';
ALTER TABLE companies ADD COLUMN IF NOT EXISTS portal_status TEXT NOT NULL DEFAULT 'draft';

CREATE INDEX IF NOT EXISTS idx_companies_client ON companies(is_client, name) WHERE is_client;

CREATE TABLE IF NOT EXISTS company_hosts (
    id         BIGSERIAL PRIMARY KEY,
    company_id BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    hostname   TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','retired')),
    -- The month the host was added (YYYY-MM); the quota is counted per month.
    month_key  TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    retired_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_company_hosts_active
    ON company_hosts(company_id, lower(hostname)) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS idx_company_hosts_company ON company_hosts(company_id, id);
CREATE INDEX IF NOT EXISTS idx_company_hosts_month ON company_hosts(company_id, month_key);
