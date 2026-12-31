package ledger

// The line for an export of a fleet's database.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ExportedReason is an Exported line's reason: the tables and rows written
// and the folder that holds them; or what failed.
func ExportedReason(e spec.EngineExported, err error) string {
	if err != nil {
		return fmt.Sprintf("not exported: %v", err)
	}
	var rows int64
	for _, t := range e.Tables {
		rows += t.Rows
	}
	return fmt.Sprintf("%d tables, %d rows, to %s", len(e.Tables), rows, e.Folder)
}

// ExportedLine is the line after head on machine's chain that says what an
// export of project's database wrote at at, or why it did not.
func ExportedLine(head spec.Head, machine, project string, at time.Time, e spec.EngineExported, err error) ([]byte, error) {
	return engineLine(head, machine, project, at, Exported, ExportedReason(e, err))
}
