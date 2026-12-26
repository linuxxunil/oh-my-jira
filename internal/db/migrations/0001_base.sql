CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE worker_heartbeat (
  id int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  beat_at timestamptz NOT NULL
);
