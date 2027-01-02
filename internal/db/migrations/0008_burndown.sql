ALTER TABLE boards ADD swimlane text NOT NULL DEFAULT '' CHECK (swimlane IN ('','epic','assignee'));
ALTER TABLE boards ADD quick_filters jsonb NOT NULL DEFAULT '[]';

-- sprint 內 issue 的狀態快照，只增不改；burndown 依此計算。
-- 由觸發器寫入，工時記錄、轉換、匯入與同步等所有寫入路徑都會留下紀錄。
CREATE TABLE sprint_events (
  id bigserial PRIMARY KEY, sprint_id bigint NOT NULL REFERENCES sprints ON DELETE CASCADE,
  issue_id bigint NOT NULL REFERENCES issues, at timestamptz NOT NULL DEFAULT clock_timestamp(),
  present boolean NOT NULL, done boolean NOT NULL, remaining int NOT NULL
);
CREATE INDEX ON sprint_events (sprint_id, id);

CREATE FUNCTION ohj_sprint_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE is_done boolean;
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF NEW.sprint_id IS NOT DISTINCT FROM OLD.sprint_id AND NEW.status_id = OLD.status_id
       AND NEW.remaining_estimate IS NOT DISTINCT FROM OLD.remaining_estimate AND NEW.voided = OLD.voided THEN
      RETURN NULL;
    END IF;
    IF OLD.sprint_id IS NOT NULL AND NEW.sprint_id IS DISTINCT FROM OLD.sprint_id THEN
      INSERT INTO sprint_events (sprint_id, issue_id, present, done, remaining) VALUES (OLD.sprint_id, NEW.id, false, false, 0);
    END IF;
  END IF;
  IF NEW.sprint_id IS NOT NULL THEN
    SELECT category = 'done' INTO is_done FROM statuses WHERE id = NEW.status_id;
    INSERT INTO sprint_events (sprint_id, issue_id, present, done, remaining)
      VALUES (NEW.sprint_id, NEW.id, NOT NEW.voided, is_done, coalesce(NEW.remaining_estimate, 0));
  END IF;
  RETURN NULL;
END $$;
CREATE TRIGGER sprint_event AFTER INSERT OR UPDATE ON issues FOR EACH ROW EXECUTE FUNCTION ohj_sprint_event();
