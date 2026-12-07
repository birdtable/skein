package acceptance

import "github.com/birdtable/skein/internal/facts/ledger"

// the tests keep the ledger in the file, as the program is wired
func init() { ledger.Use(ledger.File{}) } //nolint:gochecknoinits // the Book of this test binary, wired once
