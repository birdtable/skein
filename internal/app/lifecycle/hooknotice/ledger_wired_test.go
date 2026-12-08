package hooknotice

import "github.com/birdtable/skein/internal/facts/ledger"

// kept is this test binary's ledger, in memory, the Book's fake.
var kept = &ledger.Memory{} //nolint:gochecknoglobals // the Book of this test binary, wired once

func init() { ledger.Use(kept) } //nolint:gochecknoinits // the Book of this test binary, wired once
