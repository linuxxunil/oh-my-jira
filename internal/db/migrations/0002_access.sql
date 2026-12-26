CREATE TABLE users (
  id bigserial PRIMARY KEY,
  username citext NOT NULL UNIQUE,
  display_name text NOT NULL,
  email text NOT NULL DEFAULT '',
  kind text NOT NULL CHECK (kind IN ('ldap','local','placeholder')),
  password_hash text,
  hq_username citext UNIQUE,
  is_admin boolean NOT NULL DEFAULT false,
  active boolean NOT NULL DEFAULT true,
  locale text NOT NULL DEFAULT 'zh-TW',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
  token_hash bytea PRIMARY KEY,
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  expires_at timestamptz NOT NULL
);
CREATE INDEX ON sessions (user_id);

CREATE TABLE groups (id bigserial PRIMARY KEY, name citext NOT NULL UNIQUE);
CREATE TABLE group_members (
  group_id bigint NOT NULL REFERENCES groups ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  PRIMARY KEY (group_id, user_id)
);

CREATE TABLE projects (
  id bigserial PRIMARY KEY,
  key text NOT NULL UNIQUE CHECK (key ~ '^[A-Z][A-Z0-9_]+$'),
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  lead_id bigint REFERENCES users,
  local_seq integer NOT NULL DEFAULT 0,
  hq_id text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE roles (id bigserial PRIMARY KEY, name text NOT NULL UNIQUE);
CREATE TABLE role_permissions (
  role_id bigint NOT NULL REFERENCES roles ON DELETE CASCADE,
  permission text NOT NULL CHECK (permission IN
    ('browse','create','edit','transition','assign','delete_content','manage_sprints','administer')),
  PRIMARY KEY (role_id, permission)
);
CREATE TABLE project_role_actors (
  id bigserial PRIMARY KEY,
  project_id bigint NOT NULL REFERENCES projects ON DELETE CASCADE,
  role_id bigint NOT NULL REFERENCES roles ON DELETE CASCADE,
  user_id bigint REFERENCES users ON DELETE CASCADE,
  group_id bigint REFERENCES groups ON DELETE CASCADE,
  CHECK ((user_id IS NULL) <> (group_id IS NULL)),
  UNIQUE NULLS NOT DISTINCT (project_id, role_id, user_id, group_id)
);
CREATE INDEX ON project_role_actors (user_id);
CREATE INDEX ON project_role_actors (group_id);

INSERT INTO roles (name) VALUES ('管理者'), ('成員'), ('檢視者');
INSERT INTO role_permissions
  SELECT r.id, p FROM roles r, unnest(ARRAY['browse','create','edit','transition','assign','delete_content','manage_sprints','administer']) p WHERE r.name = '管理者';
INSERT INTO role_permissions
  SELECT r.id, p FROM roles r, unnest(ARRAY['browse','create','edit','transition','assign']) p WHERE r.name = '成員';
INSERT INTO role_permissions SELECT id, 'browse' FROM roles WHERE name = '檢視者';

-- 總部權杖：密文只有持私鑰的 worker 能解開。user_id NULL 代表服務權杖（目前由環境變數提供）。
CREATE TABLE hq_tokens (
  user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
  ciphertext bytea NOT NULL,
  last4 text NOT NULL,
  expires_at date NOT NULL,
  status text NOT NULL DEFAULT 'unverified' CHECK (status IN ('unverified','valid','invalid')),
  checked_at timestamptz,
  reminded_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE hq_token_access_log (
  id bigserial PRIMARY KEY,
  user_id bigint NOT NULL,
  purpose text NOT NULL,
  at timestamptz NOT NULL DEFAULT now()
);

-- 系統狀態（例如服務權杖提醒是否已寄出）
CREATE TABLE app_state (key text PRIMARY KEY, value text NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
