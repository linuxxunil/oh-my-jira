CREATE TABLE workflows (
  id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE,
  definition jsonb NOT NULL,          -- 已發布版本
  draft jsonb,                        -- 修改中的版本
  updated_at timestamptz NOT NULL DEFAULT now()
);
-- issue_type_id NULL 表示專案預設
CREATE TABLE workflow_schemes (
  project_id bigint NOT NULL REFERENCES projects, issue_type_id bigint REFERENCES issue_types,
  workflow_id bigint NOT NULL REFERENCES workflows,
  UNIQUE NULLS NOT DISTINCT (project_id, issue_type_id)
);
-- 內建預設流程（狀態 1 待辦、2 進行中、3 完成；resolution 1 = Done）
INSERT INTO workflows (name, definition) VALUES ('預設流程', '{
  "statuses": [1,2,3], "initial": 1, "transitions": [
    {"id":"start","name":"開始進行","from":[1],"to":2},
    {"id":"stop","name":"退回待辦","from":[2],"to":1},
    {"id":"done","name":"完成","from":[1,2],"to":3,"screen":[{"field":"resolutionId"},{"field":"comment"}],
     "postFunctions":[{"type":"set_resolution","resolutionId":1}]},
    {"id":"reopen","name":"重新開啟","from":[3],"to":1,"postFunctions":[{"type":"clear_resolution"}]}
  ]}');
