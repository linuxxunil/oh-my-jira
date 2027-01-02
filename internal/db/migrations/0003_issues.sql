CREATE TABLE statuses (
  id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE,
  category text NOT NULL CHECK (category IN ('todo','doing','done')), hq_id text
);
CREATE TABLE resolutions (id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE, position int NOT NULL DEFAULT 0);
CREATE TABLE priorities (id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE, rank int NOT NULL);
INSERT INTO statuses (name, category) VALUES ('待辦','todo'), ('進行中','doing'), ('完成','done');
INSERT INTO resolutions (name, position) VALUES ('Done',1), ('Won''t Fix',2), ('Duplicate',3), ('Cannot Reproduce',4);
INSERT INTO priorities (name, rank) VALUES ('Highest',1), ('High',2), ('Medium',3), ('Low',4), ('Lowest',5);

CREATE TABLE issue_types (
  id bigserial PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects,
  name citext NOT NULL, kind text NOT NULL CHECK (kind IN ('epic','standard','subtask')), hq_id text,
  UNIQUE (project_id, name)
);
CREATE TABLE components (
  id bigserial PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects,
  name citext NOT NULL, description text NOT NULL DEFAULT '', lead_id bigint REFERENCES users, hq_id text,
  UNIQUE (project_id, name)
);
CREATE TABLE versions (
  id bigserial PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects,
  name citext NOT NULL, description text NOT NULL DEFAULT '',
  released boolean NOT NULL DEFAULT false, archived boolean NOT NULL DEFAULT false,
  start_date date, release_date date, position int NOT NULL DEFAULT 0, hq_id text,
  UNIQUE (project_id, name)
);
CREATE TABLE custom_fields (
  id bigserial PRIMARY KEY, name text NOT NULL UNIQUE,
  type text NOT NULL CHECK (type IN ('text','textarea','number','date','select','multiselect','cascade','user','labels','version','unsupported')),
  options jsonb NOT NULL DEFAULT '[]', hq_id text
);
-- 畫面設定：issue_type_id NULL 表示專案預設
CREATE TABLE screens (
  project_id bigint NOT NULL REFERENCES projects, issue_type_id bigint REFERENCES issue_types,
  kind text NOT NULL CHECK (kind IN ('create','edit','view')), fields jsonb NOT NULL,
  UNIQUE NULLS NOT DISTINCT (project_id, issue_type_id, kind)
);

CREATE TABLE issues (
  id bigserial PRIMARY KEY,
  project_id bigint NOT NULL REFERENCES projects,
  type_id bigint NOT NULL REFERENCES issue_types,
  key text NOT NULL UNIQUE,
  summary text NOT NULL,
  description text NOT NULL DEFAULT '',
  environment text NOT NULL DEFAULT '',
  status_id bigint NOT NULL REFERENCES statuses,
  resolution_id bigint REFERENCES resolutions,
  priority_id bigint REFERENCES priorities,
  assignee_id bigint REFERENCES users,
  reporter_id bigint REFERENCES users,
  creator_id bigint REFERENCES users,
  parent_id bigint REFERENCES issues,
  epic_id bigint REFERENCES issues,
  parent_link_id bigint REFERENCES issues,
  labels text[] NOT NULL DEFAULT '{}',
  duedate date,
  original_estimate int,
  remaining_estimate int,
  time_spent int NOT NULL DEFAULT 0,
  custom jsonb NOT NULL DEFAULT '{}',
  rank text COLLATE "C" NOT NULL DEFAULT '',
  version bigint NOT NULL DEFAULT 1,
  voided boolean NOT NULL DEFAULT false,
  ref_only boolean NOT NULL DEFAULT false,
  restricted boolean NOT NULL DEFAULT false,
  hq_id text UNIQUE,
  hq_key text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz
);
CREATE INDEX ON issues (project_id, updated_at);
CREATE INDEX ON issues (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX ON issues (epic_id) WHERE epic_id IS NOT NULL;
CREATE INDEX ON issues (parent_link_id) WHERE parent_link_id IS NOT NULL;

CREATE TABLE issue_aliases (alias text PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues);
CREATE INDEX ON issue_aliases (issue_id);
CREATE TABLE issue_components (issue_id bigint NOT NULL REFERENCES issues, component_id bigint NOT NULL REFERENCES components, PRIMARY KEY (issue_id, component_id));
CREATE TABLE issue_versions (
  issue_id bigint NOT NULL REFERENCES issues, version_id bigint NOT NULL REFERENCES versions,
  kind text NOT NULL CHECK (kind IN ('fix','affects')), PRIMARY KEY (issue_id, version_id, kind)
);
CREATE INDEX ON issue_versions (version_id);

CREATE TABLE comments (
  id bigserial PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues, author_id bigint REFERENCES users,
  body text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz, deleted_by bigint REFERENCES users, hq_id text
);
CREATE INDEX ON comments (issue_id);
CREATE TABLE attachments (
  id bigserial PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues, author_id bigint REFERENCES users,
  filename text NOT NULL, size bigint NOT NULL, mime text NOT NULL, path text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz, deleted_by bigint REFERENCES users, hq_id text
);
CREATE INDEX ON attachments (issue_id);
CREATE TABLE worklogs (
  id bigserial PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues, author_id bigint REFERENCES users,
  seconds int NOT NULL CHECK (seconds > 0), started_at timestamptz NOT NULL, comment text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz, deleted_by bigint REFERENCES users, hq_id text
);
CREATE INDEX ON worklogs (issue_id);
CREATE TABLE link_types (id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE, outward text NOT NULL, inward text NOT NULL, hq_id text);
INSERT INTO link_types (name, outward, inward) VALUES
  ('Blocks','blocks','is blocked by'), ('Cloners','clones','is cloned by'),
  ('Duplicate','duplicates','is duplicated by'), ('Relates','relates to','relates to');
CREATE TABLE issue_links (
  id bigserial PRIMARY KEY, type_id bigint NOT NULL REFERENCES link_types,
  source_id bigint NOT NULL REFERENCES issues, target_id bigint NOT NULL REFERENCES issues,
  created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz, deleted_by bigint REFERENCES users, hq_id text,
  CHECK (source_id <> target_id)
);
CREATE UNIQUE INDEX ON issue_links (type_id, source_id, target_id) WHERE deleted_at IS NULL;
CREATE INDEX ON issue_links (target_id);
CREATE TABLE remote_links (
  id bigserial PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues, url text NOT NULL, title text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz, deleted_by bigint REFERENCES users, hq_id text
);
CREATE INDEX ON remote_links (issue_id);
CREATE TABLE watchers (issue_id bigint NOT NULL REFERENCES issues, user_id bigint NOT NULL REFERENCES users, PRIMARY KEY (issue_id, user_id));
CREATE TABLE votes (issue_id bigint NOT NULL REFERENCES issues, user_id bigint NOT NULL REFERENCES users, PRIMARY KEY (issue_id, user_id));

-- 變更歷史：一次操作一列，items = [{field, from, to, fromText, toText}]
CREATE TABLE changes (
  id bigserial PRIMARY KEY, issue_id bigint NOT NULL REFERENCES issues, actor_id bigint REFERENCES users,
  source text NOT NULL CHECK (source IN ('user','import','sync')), at timestamptz NOT NULL DEFAULT now(), items jsonb NOT NULL
);
CREATE INDEX ON changes (issue_id, id);

-- 通知；email_due 非 NULL 代表待寄信（worker 以此重試）
CREATE TABLE notifications (
  id bigserial PRIMARY KEY, user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  issue_id bigint NOT NULL REFERENCES issues, actor_id bigint REFERENCES users,
  event text NOT NULL, in_app boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(), read_at timestamptz,
  email_due timestamptz, email_attempts int NOT NULL DEFAULT 0, emailed_at timestamptz
);
CREATE INDEX ON notifications (user_id, id DESC);
CREATE INDEX ON notifications (email_due) WHERE email_due IS NOT NULL;
CREATE TABLE notify_prefs (
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE, event text NOT NULL,
  email boolean NOT NULL, in_app boolean NOT NULL, PRIMARY KEY (user_id, event)
);

-- 搜尋索引 outbox：任何路徑修改 issue 都會留下待索引紀錄
CREATE TABLE search_outbox (id bigserial PRIMARY KEY, issue_id bigint NOT NULL, at timestamptz NOT NULL DEFAULT now());

CREATE FUNCTION ohj_issue_touch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN NEW.version := OLD.version + 1; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER issue_version BEFORE UPDATE ON issues FOR EACH ROW EXECUTE FUNCTION ohj_issue_touch();
CREATE FUNCTION ohj_issue_outbox() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO search_outbox(issue_id) VALUES (NEW.id);
  RETURN NULL;
END $$;
CREATE TRIGGER issue_outbox AFTER INSERT OR UPDATE ON issues FOR EACH ROW EXECUTE FUNCTION ohj_issue_outbox();

CREATE FUNCTION ohj_no_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'issue 不可刪除' USING ERRCODE = 'restrict_violation';
END $$;
CREATE TRIGGER issue_no_delete BEFORE DELETE ON issues FOR EACH ROW EXECUTE FUNCTION ohj_no_delete();
CREATE TRIGGER issue_no_truncate BEFORE TRUNCATE ON issues EXECUTE FUNCTION ohj_no_delete();
