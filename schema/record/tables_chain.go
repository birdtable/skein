package record

// The chain and its governance: each action skein took or
// refused, each ledger head published outside, and each erasure or
// redaction. Times are integer Unix milliseconds; a hash or a digest is
// its bytes. A column that may be unread is nullable: NULL is unread,
// never 0. ledger is runs.jsonl's line read into the record, with the
// file and byte it came from (source_id, at_offset), so trace_v reaches
// it; a line written before schema 2 has no chain, so its hashes are NULL.
// A row the Engine writes into a fleet's database was read from no file,
// so its source_id and at_offset are NULL.
// An anchors row is the fleet Orchestrator's; tombstones stays empty.

// chainClassFull is the ledger's default content class.
var chainClassFull = "'full'"

// init registers ledger, anchors and tombstones, as registry.go asks of
// each table's file. Their column names repeat because tables
// share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "ledger", Kind: Fact, Class: ClassChain, PrimaryKey: []string{"machine", "seq"},
		Note: "one action skein took or refused, one message, one answer, one brief, one memory write; today's runs.jsonl Line",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "seq", Type: Integer, Note: "the line's place in its machine's ledger"},
			{Name: "at", Type: Time},
			{Name: "project", Type: Text, Nullable: true, Note: "NULL for the machine's scope"},
			{Name: "agent", Type: Text, Nullable: true},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "action", Type: Text, Note: "open"},
			{Name: "reason", Type: Text, Nullable: true},
			{Name: "by", Type: Text, Nullable: true, Note: "who asked: the caller's agent, or operator"},
			{Name: "config_version_id", Type: Text, Nullable: true},
			{Name: "payload_digest", Type: Blob, Nullable: true},
			{Name: "prev_hash", Type: Blob, Nullable: true, Note: "NULL on a machine's first line and before schema 2"},
			{Name: "hash", Type: Blob, Nullable: true, Note: "NULL before schema 2"},
			{Name: "class", Type: Text, Default: &chainClassFull, Check: "class IN ('full', 'redacted', 'hash', 'pointer')"},
			{Name: "region", Type: Text, Nullable: true},
			{Name: "tenant", Type: Text, Nullable: true},
			{Name: "source_id", Type: Integer, Nullable: true, Note: "the file the line was read from; NULL for a row the Engine wrote, read from no file"},
			{Name: "at_offset", Type: Integer, Nullable: true, Note: "the line's byte in its file, for trace_v; NULL as source_id is"},
		},
	})
	Register(Table{
		Name: "anchors", Kind: Fact, Class: ClassChain, PrimaryKey: []string{"machine", "anchored_at"},
		Note: "one ledger head published outside, or a gap where none came back (PR-35)",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "anchored_at", Type: Time},
			{Name: "seq", Type: Integer, Note: "the head's place in the machine's ledger"},
			{Name: "hash", Type: Blob, Note: "the head's hash"},
			{Name: "anchor_kind", Type: Text,
				Note: "a time stamp service, a write-once store, the Engine for its remotes' heads, the server"},
			{Name: "receipt_pointer", Type: Text, Nullable: true, Note: "NULL is a recorded gap: no receipt came back"},
			{Name: "reason", Type: Text, Nullable: true, Note: "why no receipt came back; set where receipt_pointer is NULL",
				Check: "(reason IS NULL) = (receipt_pointer IS NOT NULL)"},
		},
	})
	Register(Table{
		Name: "tombstones", Kind: Fact, Class: ClassChain, PrimaryKey: []string{"id"},
		Note: "one erasure or redaction, recorded (PR-26, PR-69); empty",
		Columns: []Column{
			{Name: "id", Type: Text},
			{Name: "entity_kind", Type: Text},
			{Name: "entity_id", Type: Text},
			{Name: "field", Type: Text, Nullable: true, Note: "NULL where the whole entity went"},
			{Name: "why", Type: Text, Note: "a code, never text"},
			{Name: "by", Type: Text, Note: "a person's role"},
			{Name: "at", Type: Time},
			{Name: "kept", Type: Text, Check: "kept IN ('digest', 'pointer', 'nothing')"},
			{Name: "ledger_machine", Type: Text, Note: "the machine whose ledger line recorded it"},
			{Name: "ledger_seq", Type: Integer, Note: "the ledger line that recorded it"},
		},
	})
}
