package index

import "github.com/birdtable/skein/internal/facts/ledger"

// LedgerBook is this test binary's ledger, in memory, the Book's fake.
var LedgerBook = &ledger.Memory{} //nolint:gochecknoglobals // the Book of this test binary, wired once

func init() { ledger.Use(LedgerBook) } //nolint:gochecknoinits // the Book of this test binary, wired once
