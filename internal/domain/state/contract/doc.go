// Package contract holds the values other packages take from internal/domain/state:
// a State and the eleven, the status ladder's rungs and readings, and the Source
// interface a session list comes through, with its registry and fake. It imports only
// the standard library and the kernel, so a caller that names a state never takes the
// state table with it.
package contract
