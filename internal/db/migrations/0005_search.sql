CREATE TABLE filters (
  id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users,
  name text NOT NULL, jql text NOT NULL, shared_all boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (owner_id, name)
);
CREATE TABLE filter_shares (
  filter_id bigint NOT NULL REFERENCES filters ON DELETE CASCADE,
  group_id bigint REFERENCES groups ON DELETE CASCADE, project_id bigint REFERENCES projects,
  CHECK (num_nonnulls(group_id, project_id) = 1), UNIQUE NULLS NOT DISTINCT (filter_id, group_id, project_id)
);
CREATE TABLE filter_favourites (
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  filter_id bigint NOT NULL REFERENCES filters ON DELETE CASCADE, PRIMARY KEY (user_id, filter_id)
);

-- 使用者改名時，他指派或回報的 issue 需重新索引（排序用的名稱存在索引中）
CREATE FUNCTION ohj_user_rename() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO search_outbox(issue_id) SELECT id FROM issues WHERE assignee_id = NEW.id OR reporter_id = NEW.id;
  RETURN NULL;
END $$;
CREATE TRIGGER user_rename AFTER UPDATE OF display_name ON users FOR EACH ROW
  WHEN (OLD.display_name IS DISTINCT FROM NEW.display_name) EXECUTE FUNCTION ohj_user_rename();
