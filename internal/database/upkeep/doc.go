// Package upkeep is the care of the databases: a backup and the newest one, a
// restore with the gap it leaves in the record, an export, and the bytes
// each takes on disk; and a Keeper's sweep of old rows, size limit,
// compaction and measures over the databases a program holds open.
//
// It imports the store and the ledger's lines and nothing of the Engine,
// which reaches it through ports of its own that cmd/skein-engine fills.
// Which database is open, who owns it and what waits for whom stay the
// Engine's.
//
// The store needs cgo, so each file that reaches it does too, and with cgo
// off the package leaves them out.
package upkeep
