package root

import "github.com/birdtable/skein/internal/facts/ledger"

// the tests keep the ledger in memory, the Book's fake
func init() { ledger.Use(&ledger.Memory{}); ledger.Register() } //nolint:gochecknoinits // the Book of this test binary, wired once, and the port its readers and writers reach it by
