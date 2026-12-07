package ledger

import (
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// HasDatabase is whether project has its own database under d, beside its
// ledger. A name no project may have, and one that can't be read, have none.
func HasDatabase(d paths.Dirs, project string) bool {
	db, err := d.FleetDatabase(project)
	if err != nil {
		return false
	}
	_, err = os.Stat(db)
	return err == nil
}
