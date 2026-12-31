package spec

import "io"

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
