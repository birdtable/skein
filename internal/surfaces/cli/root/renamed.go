package root

import (
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// renamedBlock is what help says of the names 0.6 retired: each is refused
// with the one to type (internal/kernel/retired), so help lists none, and its one
// example is that table's own row.
func renamedBlock() string {
	up, _ := retired.Find(retired.Command, names.VerbUp)
	return names.Expand("A name 0.6 retired is refused, naming the new one: " + names.Tool + " " + up.Old + ` is now
skein {up}. skein {check} finds old names in the roster's
skills and allow rules.`)
}
