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

// ExportedLine is machine's line, with no place on its chain yet, that says
// what an export of project's database by the program by, the Engine for "",
// wrote at at, or why it did not.
func ExportedLine(machine, project, by string, at time.Time, e spec.EngineExported, err error) ([]byte, error) {
	return programLine(machine, project, by, at, Exported, ExportedReason(e, err))
}
