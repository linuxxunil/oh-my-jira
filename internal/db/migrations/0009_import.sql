-- 匯入批次與其結果
CREATE TABLE import_runs (
  id bigserial PRIMARY KEY,
  mode text NOT NULL CHECK (mode IN ('preview','import')),
  projects text[] NOT NULL,
  jql text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','failed')),
  requested_by bigint REFERENCES users,
  created_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz,
  summary jsonb NOT NULL DEFAULT '{}',
  error text NOT NULL DEFAULT ''
);
CREATE TABLE import_items (
  id bigserial PRIMARY KEY,
  run_id bigint NOT NULL REFERENCES import_runs ON DELETE CASCADE,
  kind text NOT NULL, key text NOT NULL,
  outcome text NOT NULL CHECK (outcome IN ('skipped','failed')),
  reason text NOT NULL
);
CREATE INDEX ON import_items (run_id, id);

-- 匯入當下的總部內容：略過未變更者，並作為之後同步的比對基準
CREATE TABLE hq_base (
  issue_id bigint PRIMARY KEY REFERENCES issues,
  hq_updated text NOT NULL,
  complete boolean NOT NULL,
  data jsonb NOT NULL,
  imported_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE changes ADD hq_id text;
CREATE UNIQUE INDEX ON changes (issue_id, hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON comments (hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON attachments (hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON worklogs (hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON issue_links (hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON remote_links (issue_id, hq_id) WHERE hq_id IS NOT NULL;
CREATE UNIQUE INDEX ON projects (hq_id) WHERE hq_id IS NOT NULL;
