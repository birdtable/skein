package acceptance

import "github.com/birdtable/skein/internal/facts/ledger"

// the tests keep the ledger in memory, the Book's fake
func init() { ledger.Use(&ledger.Memory{}) } //nolint:gochecknoinits // the Book of this test binary, wired once
