package doctor

// What doctor says of each database's record: the version its last step left
// it at and what it holds, read from the open database.

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SchemaLines is a line for each database in held: its record's version and
// how many tables and views it holds. One that was not open is said to be
// so, and one that could not be read is said unread, neither with a count.
func SchemaLines(held []spec.HeldSchema) []string {
	lines := make([]string, 0, len(held))
	for _, h := range held {
		line := "database " + h.Database + ": "
		switch {
		case !h.Open:
			line += "not open, so its record's version was not read"
			if h.Unread != "" {
				line += ": " + h.Unread
			}
		case h.Unread != "":
			line += "record's version unread: " + h.Unread
		default:
			line += fmt.Sprintf("record version %d, %s, %s", h.Schema.Version, plural(h.Schema.Tables, "table", "tables"), plural(h.Schema.Views, "view", "views"))
		}
		lines = append(lines, line)
	}
	return lines
}
