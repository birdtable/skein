//go:build !cgo

// Package store needs cgo: DuckDB is a C library. Built with cgo off it
// holds nothing, so an importer's build fails on the names it uses, and a
// linter for another system still finds the package.
package store
