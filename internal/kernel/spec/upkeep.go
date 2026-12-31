package spec

import (
	"context"
	"io"
)

// A HeldDatabase is a database a program holds open: the machine's, named
// "machine" with Fleet "", or a fleet's, named "fleet-<name>". What it
// can do beyond closing, a Sweeper's work or a Compactor's, is asked of DB.
type HeldDatabase struct {
	Name  string
	Fleet string
	DB    io.Closer
}

// HeldDatabases are the databases a program holds open now, the machine's
// first and then each fleet's by name. WhileOpen hands do the same ones and
// closes none of them until do returns.
type HeldDatabases interface { //nolint:iface // a port: the Engine's process fills it and database/upkeep calls it, outside spec
	Held() []HeldDatabase
	WhileOpen(do func([]HeldDatabase))
}

// An OrderedDatabase is the database one order of upkeep is for, which may
// not be open, nor openable.
type OrderedDatabase interface { //nolint:iface // a port: skein-database's process fills it and database/upkeep calls it, outside spec
	// Open opens it, and nothing closes it before the order is done.
	Open(ctx context.Context) (io.Closer, error)
	// Replace waits until nothing else uses it, closes it, has do put another
	// file in its place and opens it again. do says whether the file is
	// another now, whatever failed after.
	Replace(ctx context.Context, do func(context.Context) (replaced bool, err error)) error
}
