package engine

import (
	"fmt"
	"strings"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// tagsShown is how many of a database's memory tags its line names, the
// largest first; the rest are counted.
const tagsShown = 4

// databaseLines is the Databases part of the block: a line a database, its
// memory, temporary files, file and write-ahead log, then its largest
// memory tags, after the Engine's own Go memory, which DuckDB's is not part
// of: in use, and where the rest of what Go took went. A value the Engine did not read says unread, never 0 (R5).
func databaseLines(dbs []spec.EngineDatabase, gm spec.EngineGoMemory) []string {
	ls := []string{"Memory", fmt.Sprintf("  the Engine's Go heap %s in use, %s from the system; each database's is apart",
		size(&gm.HeapInuse), size(&gm.Sys)),
		fmt.Sprintf("    idle %s, of it returned to the system %s · collects next at %s · highest since it started %s",
			size(gm.HeapIdle), size(gm.HeapReturned), size(gm.GCGoal), size(gm.HeapHighest)), "Databases"}
	if len(dbs) == 0 {
		return append(ls, "  none read")
	}
	for _, d := range dbs {
		ls = append(ls, fmt.Sprintf("  %-14s memory %s · temp %s · file %s, WAL %s",
			d.Name, size(d.MemoryBytes), temp(d), size(d.FileBytes), size(d.WALBytes)))
		if tags := tagWords(d.Memory); tags != "" {
			ls = append(ls, "    by tag: "+tags)
		}
		for _, u := range d.Unread {
			ls = append(ls, "    unread: "+u)
		}
	}
	return ls
}

// size is n's bytes in binary units, or unread.
func size(n *int64) string {
	if n == nil {
		return "unread"
	}
	return humanize.IBytes(uint64(max(*n, 0)))
}

// temp is d's temporary files in words: none, how many and their bytes, or
// unread.
func temp(d spec.EngineDatabase) string {
	switch {
	case d.TempFiles == nil || d.TempBytes == nil:
		return "unread"
	case *d.TempFiles == 0:
		return "none"
	}
	return fmt.Sprintf("%d files, %s", *d.TempFiles, size(d.TempBytes))
}

// tagWords is tags' largest tagsShown, each with its bytes, and how many
// more there are.
func tagWords(tags []spec.MemoryTag) string {
	ws := make([]string, 0, tagsShown)
	for i, t := range tags {
		if i == tagsShown {
			ws = append(ws, fmt.Sprintf("%d more", len(tags)-tagsShown))
			break
		}
		ws = append(ws, strings.ToLower(t.Tag)+" "+size(&t.Bytes))
	}
	return strings.Join(ws, ", ")
}
