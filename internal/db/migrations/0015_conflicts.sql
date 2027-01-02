ALTER TABLE import_runs DROP CONSTRAINT import_runs_mode_check;
ALTER TABLE import_runs ADD CONSTRAINT import_runs_mode_check CHECK (mode IN ('preview','import','merge','workflow','push_preview','push'));
-- 兩邊把同一欄位改成不同值；解決前基準停在舊值，回寫也不會寫入該欄。
-- value 是總部的值（本地表示法），raw 是解決時要推進基準用的總部原始欄位。
CREATE TABLE hq_conflicts (
  issue_id bigint NOT NULL REFERENCES issues ON DELETE CASCADE,
  field text NOT NULL,
  value jsonb NOT NULL,
  raw jsonb NOT NULL,
  detected_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (issue_id, field)
);
