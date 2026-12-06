// Package differential holds the schema to PostgreSQL 18 beside the embedded
// store (13.3, ruling 69): a helper that starts PostgreSQL from a pinned,
// checksummed binary cache, on a free loopback port with a data folder of
// its own, and stops it.
//
// It is test-only and outside the binary. Its modules, embedded-postgres and
// pgx, are required by differential.mod beside this file and not by the root
// go.mod (TestRootModuleHasNoPostgres), and every file of it but this one, which
// imports nothing, is built only under the differential tag. The root go.mod
// ignores this folder, so the root's ./..., all and go mod tidy never read
// it: tidy loads every build tag but "ignore", and would otherwise add its
// modules to the root (#1573, TestRootModuleIsTidy). It is built by path,
// with its own modfile, which ignores nothing:
//
//	go test -tags differential -modfile=internal/tooling/differential/differential.mod ./internal/tooling/differential/
//
// The cache is filled by scripts/pg-cache, which alone uses the network. A
// run with no cache fails and names it; it never downloads and never skips.
package differential
