// Package upkeep is the care of the databases. Databases are their files: a
// backup and the newest one, a restore with the gap it leaves in the record,
// an export, and the bytes each takes on disk. A Keeper cares for the ones a
// program holds open: the sweep of old rows, the size limit, the compaction,
// the measures and the standing backup, and each copy a person asks for.
//
// It imports the store and the ledger's lines and nothing of the Engine,
// which reaches the Keeper through one port of its own, process.Upkeep.
// Which database is open, who owns it and what waits for whom stay the
// Engine's.
//
// The store needs cgo, so each file that reaches it does too, and with cgo
// off the package leaves them out.
package upkeep
