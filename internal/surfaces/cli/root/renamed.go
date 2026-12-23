package root

import "github.com/birdtable/skein/internal/kernel/names"

// renamedBlock is what help says of the names 0.6 retired: each is refused
// with the one to type (internal/kernel/retired), so help lists none.
func renamedBlock() string {
	return names.Expand(`A name 0.6 retired is refused, naming the new one: skein up is now
skein {up}. skein {check} finds old names in the roster's
skills and allow rules.`)
}
