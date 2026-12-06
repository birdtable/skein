/* The new version beside ddl_old.sql: the same statements spaced, cased
   and commented otherwise, which is no change, and two that add. */
create table LEDGER (machine text not null, seq integer not null,
  at integer not null, agent text,
  run_id text, -- new, and it may be NULL: additive
  action text not null,
  class text not null default 'full' check (class in ('full','redacted')),
  source_id integer not null,
  primary key (machine,seq),
  foreign key (source_id) references sources(id) deferrable initially deferred) strict,without rowid;
create index ledger_agent on ledger(agent,at);
create table notes (id text not null, body text, primary key (id)) strict;
create table sources (id integer not null, path text, [offset] integer not null default 0, primary key (id)) strict;
create table prices (model text not null, from_day text not null, primary key (model, from_day)) strict, without rowid;
create view actions_v as select l.machine, l.seq, l.action as what, count(*) n from ledger l group by l.machine, l.seq, l.action;
