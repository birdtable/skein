// Package store is the Store port (spec.Store) on DuckDB, embedded: the
// record kept in one database file, or in memory.
//
// DuckDB is a C library, so every other file needs cgo. With cgo off the
// package is this file alone and declares nothing: the linters and the
// cross builds read an empty package, and an importer's build fails naming
// what it lacks.
//
// DuckDB fetches and loads an extension on first use unless told not to.
// Open turns both off and locks the configuration, so nothing is downloaded
// when skein runs; JSON and Parquet are built into the driver's libraries
// and work with both off (the package's test holds it).
//
// A fleet's database and the machine's step forward as they are opened, one
// go-sql migrate step a version of the record (steps.go): step 1 is the
// record as v0.4.0 made it, and a database a newer skein wrote, its version
// past the last step, is refused with ErrNewer, naming both versions.
package store
