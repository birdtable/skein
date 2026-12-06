-- The old version every case of TestSQL changes: three tables, an index
-- and a view, as the SQLite store writes them.
CREATE TABLE ledger (
  machine TEXT NOT NULL,
  seq INTEGER NOT NULL,
  at INTEGER NOT NULL,
  agent TEXT,
  action TEXT NOT NULL,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted')),
  source_id INTEGER NOT NULL,
  PRIMARY KEY (machine, seq),
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE INDEX ledger_agent ON ledger (agent, at);

CREATE TABLE notes (
  id TEXT NOT NULL,
  body TEXT,
  PRIMARY KEY (id)
) STRICT;

CREATE TABLE sources (
  id INTEGER NOT NULL,
  path TEXT,
  "offset" INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
) STRICT;

CREATE VIEW actions_v AS
  SELECT l.machine, l.seq, l.action AS what, count(*) n
    FROM ledger l
   GROUP BY l.machine, l.seq, l.action;
