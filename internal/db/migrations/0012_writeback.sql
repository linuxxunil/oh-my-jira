ALTER TABLE import_runs DROP CONSTRAINT import_runs_mode_check;
ALTER TABLE import_runs ADD CONSTRAINT import_runs_mode_check CHECK (mode IN ('preview','import','workflow','push_preview','push'));
ALTER TABLE import_items DROP CONSTRAINT import_items_outcome_check;
ALTER TABLE import_items ADD CONSTRAINT import_items_outcome_check CHECK (outcome IN ('skipped','failed','planned','done','conflict'));
-- 回寫預設關閉；notify 記錄管理員確認的通知信處理方式
ALTER TABLE projects ADD writeback boolean NOT NULL DEFAULT false;
ALTER TABLE projects ADD writeback_notify text CHECK (writeback_notify IN ('suppress','accept'));
ALTER TABLE projects ADD writeback_by bigint REFERENCES users;
ALTER TABLE projects ADD writeback_at timestamptz;
-- 本地寫到總部的留言，匯入時不以總部版本（含原作者註記）覆蓋
ALTER TABLE comments ADD pushed boolean NOT NULL DEFAULT false;
CREATE TABLE hq_writeback (only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row), paused boolean NOT NULL DEFAULT false, reason text NOT NULL DEFAULT '');
INSERT INTO hq_writeback DEFAULT VALUES;
-- 送出建立請求前先記錄；存在此列代表結果未確認，絕不再次送出
CREATE TABLE hq_creates (issue_id bigint PRIMARY KEY REFERENCES issues, marker text NOT NULL, attempted_at timestamptz NOT NULL DEFAULT now());
-- 回寫以總部 ID 指定優先序與解決方式；匯入時記錄
ALTER TABLE priorities ADD hq_id text;
ALTER TABLE resolutions ADD hq_id text;
