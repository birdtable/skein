package record

import "strings"

// Large content: a payload too large for the row that names it, kept once
// as a row of content found by its sha256, so the same bytes from two
// fleets or two events are one row. A writer puts a payload with INSERT
// ... ON CONFLICT DO NOTHING on its digest, and a reader hashes the bytes
// it read again before it takes them. There are no blob files beside it.
//
// One database writer holds every payload, each up to maxContent bytes, so
// a payload is that writer's to commit and to checkpoint whole, and a copy
// of the database holds every payload in it.

// maxContent is the most bytes one payload holds: the hook reads at most a
// few MiB of payload, so a size past this is no payload skein wrote.
const maxContent = "67108864" // 64 MiB

// init registers content, as registry.go asks of each table's file.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "content", Kind: Reference, PrimaryKey: []string{"digest"},
		Note: "a large payload kept once, found by its sha256",
		Columns: []Column{
			// A class per character, not a negated one: SQLite negates a
			// GLOB class with ^ and DuckDB with !, and both read this alike.
			{Name: "digest", Type: Text, Check: "digest GLOB '" + strings.Repeat("[0-9a-f]", 64) + "'",
				Note: "the sha256 of bytes, in lower-case hex"},
			{Name: "bytes", Type: Blob, Check: "length(bytes) BETWEEN 1 AND " + maxContent, Note: "the payload"},
		},
	})
}
