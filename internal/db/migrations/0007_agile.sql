CREATE TABLE boards (
  id bigserial PRIMARY KEY, name text NOT NULL, type text NOT NULL CHECK (type IN ('scrum','kanban')),
  project_id bigint NOT NULL REFERENCES projects, filter_id bigint NOT NULL REFERENCES filters,
  columns jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), hq_id text
);
CREATE TABLE sprints (
  id bigserial PRIMARY KEY, board_id bigint NOT NULL REFERENCES boards ON DELETE CASCADE,
  name text NOT NULL, goal text NOT NULL DEFAULT '',
  state text NOT NULL DEFAULT 'future' CHECK (state IN ('future','active','closed')),
  start_at timestamptz, end_at timestamptz, completed_at timestamptz, hq_id text
);
CREATE UNIQUE INDEX one_active_sprint ON sprints (board_id) WHERE state = 'active';
ALTER TABLE issues ADD sprint_id bigint REFERENCES sprints ON DELETE SET NULL;
CREATE INDEX ON issues (sprint_id) WHERE sprint_id IS NOT NULL;
CREATE INDEX ON issues (rank);

-- 排序鍵預設依建立順序；固定寬度且以 'V' 結尾，任兩鍵之間都能再插入
CREATE FUNCTION ohj_issue_rank() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.rank = '' THEN NEW.rank := 'm' || lpad(NEW.id::text, 12, '0') || 'V'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER issue_rank BEFORE INSERT ON issues FOR EACH ROW EXECUTE FUNCTION ohj_issue_rank();
UPDATE issues SET rank = 'm' || lpad(id::text, 12, '0') || 'V' WHERE rank = '';
