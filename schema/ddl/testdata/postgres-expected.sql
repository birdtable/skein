CREATE TABLE IF NOT EXISTS claims (
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  value TEXT NOT NULL,
  confidence TEXT NOT NULL CHECK (confidence IN ('exact', 'derived', 'apportioned', 'declared', 'guessed')),
  at BIGINT NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, field, source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS ledger (
  machine TEXT NOT NULL,
  seq BIGINT NOT NULL,
  at BIGINT NOT NULL,
  project TEXT,
  agent TEXT,
  run_id TEXT,
  action TEXT NOT NULL,
  reason TEXT,
  by TEXT,
  config_version_id TEXT,
  payload_digest BYTEA,
  prev_hash BYTEA,
  hash BYTEA,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  region TEXT,
  tenant TEXT,
  source_id BIGINT,
  at_offset BIGINT,
  PRIMARY KEY (machine, seq)
);
CREATE TABLE IF NOT EXISTS prices (
  model TEXT NOT NULL,
  from_day TEXT NOT NULL CHECK (from_day ~ '^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$'),
  currency TEXT NOT NULL DEFAULT 'USD',
  per_mtok_in DOUBLE PRECISION,
  per_mtok_out DOUBLE PRECISION,
  per_mtok_cache_read DOUBLE PRECISION,
  per_mtok_cache_5m DOUBLE PRECISION,
  per_mtok_cache_1h DOUBLE PRECISION,
  per_mtok_in_long DOUBLE PRECISION,
  per_mtok_out_long DOUBLE PRECISION,
  per_search DOUBLE PRECISION,
  version TEXT,
  PRIMARY KEY (model, from_day)
);
CREATE TABLE IF NOT EXISTS sessions (
  id TEXT NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('main', 'subagent')),
  parent_session_id TEXT,
  project TEXT,
  agent TEXT,
  runtime TEXT,
  runtime_version TEXT,
  started_at BIGINT NOT NULL,
  ended_at BIGINT,
  "end" TEXT,
  exit BIGINT,
  transcript_path TEXT,
  transcript_digest TEXT,
  source_id BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS sources (
  id BIGINT GENERATED ALWAYS AS IDENTITY NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL,
  plugin TEXT,
  dev BIGINT,
  ino BIGINT,
  cursor TEXT,
  head_len BIGINT CHECK (head_len BETWEEN 0 AND 1024),
  head_sum BYTEA,
  path TEXT,
  url_hash TEXT,
  "offset" BIGINT NOT NULL DEFAULT 0 CHECK ("offset" >= 0),
  size BIGINT NOT NULL DEFAULT 0,
  first_read_at BIGINT NOT NULL CHECK (first_read_at BETWEEN 1000000000000 AND 100000000000000),
  last_read_at BIGINT NOT NULL,
  gone_at BIGINT,
  trust TEXT NOT NULL DEFAULT 'primary' CHECK (trust IN ('primary', 'check')),
  refused_offset BIGINT,
  refused_kind TEXT,
  refused_at BIGINT,
  PRIMARY KEY (id)
);
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'claims_source_id_fkey' AND conrelid = 'claims'::regclass) THEN
    ALTER TABLE claims ADD CONSTRAINT claims_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'sessions_parent_session_id_fkey' AND conrelid = 'sessions'::regclass) THEN
    ALTER TABLE sessions ADD CONSTRAINT sessions_parent_session_id_fkey FOREIGN KEY (parent_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'sessions_source_id_fkey' AND conrelid = 'sessions'::regclass) THEN
    ALTER TABLE sessions ADD CONSTRAINT sessions_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
