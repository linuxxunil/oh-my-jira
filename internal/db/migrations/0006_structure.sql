CREATE TABLE structures (
  id bigserial PRIMARY KEY, name text NOT NULL, description text NOT NULL DEFAULT '',
  owner_id bigint NOT NULL REFERENCES users,
  everyone_level text NOT NULL DEFAULT 'none' CHECK (everyone_level IN ('none','view','edit')),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE structure_grants (
  structure_id bigint NOT NULL REFERENCES structures ON DELETE CASCADE,
  user_id bigint REFERENCES users ON DELETE CASCADE, group_id bigint REFERENCES groups ON DELETE CASCADE,
  level text NOT NULL CHECK (level IN ('view','edit','admin')),
  CHECK (num_nonnulls(user_id, group_id) = 1), UNIQUE NULLS NOT DISTINCT (structure_id, user_id, group_id)
);
-- 節點是手動排列的森林；產生器本身也是節點，其結果不落地
CREATE TABLE structure_nodes (
  id bigserial PRIMARY KEY, structure_id bigint NOT NULL REFERENCES structures ON DELETE CASCADE,
  parent_id bigint REFERENCES structure_nodes ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
  position text COLLATE "C" NOT NULL,
  kind text NOT NULL CHECK (kind IN ('issue','folder','insert','extend','group','sort','filter')),
  issue_id bigint REFERENCES issues, title text NOT NULL DEFAULT '', config jsonb NOT NULL DEFAULT '{}',
  CHECK ((kind = 'issue') = (issue_id IS NOT NULL))
);
CREATE INDEX ON structure_nodes (structure_id, parent_id, position);
CREATE TABLE structure_history (
  id bigserial PRIMARY KEY, structure_id bigint NOT NULL REFERENCES structures ON DELETE CASCADE,
  actor_id bigint NOT NULL REFERENCES users, at timestamptz NOT NULL DEFAULT now(),
  op text NOT NULL, summary text NOT NULL, undo jsonb NOT NULL, undone_at timestamptz
);
CREATE INDEX ON structure_history (structure_id, id);
CREATE TABLE structure_views (
  id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  name text NOT NULL, columns jsonb NOT NULL, shared boolean NOT NULL DEFAULT false,
  UNIQUE (owner_id, name)
);
