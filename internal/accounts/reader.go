package accounts

// The reader half of this package is internal/adapters/account/cswap (#796). These aliases
// keep its callers compiling.

import "github.com/birdtable/skein/internal/adapters/account/cswap"

// The reader's types.
type (
	// Account is cswap.Account.
	Account = cswap.Account
	// Report is cswap.Report.
	Report = cswap.Report
	// Source is cswap.Source.
	Source = cswap.Source
	// Cswap is cswap.Cswap.
	Cswap = cswap.Cswap
	// Fake is cswap.Fake.
	Fake = cswap.Fake
	// Port is cswap.Port, cswap's files through the Accounts port (#2063).
	Port = cswap.Port
)

// The reader's functions and its error.
var (
	// Dir is cswap.Dir.
	Dir = cswap.Dir
	// Read is cswap.Read.
	Read = cswap.Read
	// Reader is cswap.Reader.
	Reader = cswap.Reader
	// Sources is cswap.Sources.
	Sources = cswap.Sources
	// CheckLabel is cswap.CheckLabel.
	CheckLabel = cswap.CheckLabel
	// ErrNoSwitcher is cswap.ErrNoSwitcher.
	ErrNoSwitcher = cswap.ErrNoSwitcher
)
