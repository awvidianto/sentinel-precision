-- Company legal documents. Metadata lives here; the bytes live outside the
-- browsable workspace (keyDir/portal-docs) and are served by an authorised handler.
-- Documents never block a run: the operator approval gate is the real control.
CREATE TABLE IF NOT EXISTS company_documents (
    id          BIGSERIAL PRIMARY KEY,
    company_id  BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('authorization_letter','nda','sow')),
    filename    TEXT NOT NULL,
    stored_name TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size_bytes  BIGINT NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected')),
    note        TEXT NOT NULL DEFAULT '',
    uploaded_by TEXT NOT NULL DEFAULT '',
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed_by TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_company_documents_company ON company_documents(company_id, kind, id DESC);
CREATE INDEX IF NOT EXISTS idx_company_documents_pending ON company_documents(status, id DESC) WHERE status = 'pending';
