package record

// Where it came from: each file or feed read, how to
// resume it, each second source's value for a fact, and the declared order
// of sources. Times are integer Unix milliseconds. A column that may be
// unread is nullable: NULL is unread, never 0 (R5). sources is today's
// table (internal/index/sql.go) plus plugin, cursor, url_hash and
// trust, and refused_offset, refused_kind and refused_at. A source that is a file has
// dev, ino, its head and its path; one that is a feed has its cursor and
// its URL's hash; so each of those may be NULL.

// sourcesZero and sourcesPrimary are these tables' column defaults.
var (
	sourcesZero    = "0"
	sourcesPrimary = "'primary'"
)

// init registers sources, checkpoints, claims and source_precedence, as
// registry.go asks of each table's file (#1502). Their column names repeat
// because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "sources", Kind: Reference, PrimaryKey: []string{"id"},
		Note: "one file or feed read; today's sources with four kinds",
		Columns: []Column{
			{Name: "id", Type: Integer},
			{Name: "machine", Type: Text},
			{Name: "kind", Type: Text,
				Note: "open: transcript, spool, ledger, runlog, forge, tracker, ci, gateway, otlp, vendor_feed, ...; today's CHECK list is dropped"},
			{Name: "plugin", Type: Text, Nullable: true, Note: "the source plugin that read it"},
			{Name: "dev", Type: Integer, Nullable: true, Note: "a file's device"},
			{Name: "ino", Type: Integer, Nullable: true, Note: "a file's inode, or else the cursor"},
			{Name: "cursor", Type: Text, Nullable: true, Note: "a feed's cursor, or else the inode"},
			{Name: "head_len", Type: Integer, Nullable: true, Check: "head_len BETWEEN 0 AND 1024"},
			{Name: "head_sum", Type: Blob, Nullable: true, Note: "sha256 of the first head_len bytes"},
			{Name: "path", Type: Text, Nullable: true, Note: "where a file was last seen, not its identity; or else url_hash"},
			{Name: "url_hash", Type: Text, Nullable: true, Note: "a feed's URL, hashed; or else path"},
			{Name: "offset", Type: Integer, Default: &sourcesZero, Check: `"offset" >= 0`},
			{Name: "size", Type: Integer, Default: &sourcesZero},
			{Name: "first_read_at", Type: Integer, Check: "first_read_at BETWEEN 1000000000000 AND 100000000000000"},
			{Name: "last_read_at", Type: Integer},
			{Name: "gone_at", Type: Integer, Nullable: true, Note: "swept, or its inode reused; the row stays"},
			{Name: "trust", Type: Text, Default: &sourcesPrimary, Check: "trust IN ('primary', 'check')"},
			{Name: "refused_offset", Type: Integer, Nullable: true, Note: "where the index stopped on it"},
			{Name: "refused_kind", Type: Text, Nullable: true, Note: "the fact kind it refused"},
			{Name: "refused_at", Type: Integer, Nullable: true, Note: "when it stopped"},
		},
	})
	Register(Table{
		Name: "checkpoints", Kind: Reference, PrimaryKey: []string{"source_id"},
		Note: "how to resume a source's parse: continuation state only (009 D8)",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "format", Type: Integer, Note: "the parser's checkpoint version; another is ignored"},
			{Name: "state", Type: Blob, Check: "length(state) <= 262144"},
			{Name: "state_sum", Type: Blob, Note: "saved only when it changed"},
		},
	})
	Register(Table{
		Name: "claims", Kind: Fact, PrimaryKey: []string{"entity_kind", "entity_id", "field", "source_id", "at_offset"},
		Note: "one source's value for one fact that another source also states",
		Columns: []Column{
			{Name: "entity_kind", Type: Text},
			{Name: "entity_id", Type: Text},
			{Name: "field", Type: Text},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "value", Type: Text, Note: "the value as text, or its digest"},
			{Name: "confidence", Type: Text,
				Check: "confidence IN ('exact', 'derived', 'apportioned', 'declared', 'guessed')"},
			{Name: "at", Type: Integer},
		},
	})
	Register(Table{
		Name: "source_precedence", Kind: Auxiliary, PrimaryKey: []string{"field", "source_kind"},
		Note: "the declared order of sources as data; for work: dispatch, then pr-link, then branch, then now-line",
		Columns: []Column{
			{Name: "field", Type: Text},
			{Name: "source_kind", Type: Text},
			{Name: "rank", Type: Integer, Note: "1 is the source that wins"},
		},
	})
}
