-- Versioned prompt templates and the approval gate on portal tasks.
--
-- A template is doctrine: an engagement body split into the category,
-- description and goal sections the task needs. Versions are immutable; only the
-- active version of a key is rendered, so an edit is a new version and the prompt
-- a task was approved with stays reproducible.
CREATE TABLE IF NOT EXISTS prompt_templates (
    id         BIGSERIAL PRIMARY KEY,
    nkey       TEXT NOT NULL,
    engagement TEXT NOT NULL DEFAULT '',
    version    INTEGER NOT NULL,
    body       TEXT NOT NULL,
    active     BOOLEAN NOT NULL DEFAULT true,
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (nkey, version)
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_active ON prompt_templates(nkey) WHERE active;

ALTER TABLE tasks ADD COLUMN IF NOT EXISTS approval_status TEXT NOT NULL DEFAULT 'none'
    CHECK (approval_status IN ('none','pending','approved','rejected'));
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS approved_by     TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS approved_at     TIMESTAMPTZ;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS rejected_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS created_by      TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS prompt_snapshot TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS prompt_template_id BIGINT REFERENCES prompt_templates(id) ON DELETE SET NULL;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS company_host_id BIGINT REFERENCES company_hosts(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_tasks_approval ON tasks(approval_status, created_at DESC)
    WHERE deleted_at IS NULL AND approval_status <> 'none';

-- One host may only have one live task at a time; finished tasks drop out.
CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_live_host ON tasks(company_host_id)
    WHERE company_host_id IS NOT NULL AND deleted_at IS NULL
      AND status IN ('created','running','paused');
