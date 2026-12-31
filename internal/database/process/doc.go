// Package process is skein-database's process: one a user by its lock, which
// it takes before anything else, a local socket to this account alone, and
// the databases, each opened when it is first asked for. One that does not
// open is named with its reason, and the others are served. It ends once no
// connection has been open and no database was opening for its rest.
//
// It calls nobody: it reads no roster and no machine file, starts no program
// and never calls the Engine. cmd/skein-database is its one caller.
package process
