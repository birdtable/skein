package cmd

import "github.com/birdtable/skein/internal/kernel/spec"

// AccountsAt is the Accounts port over the switcher's files in dir, for the
// machine's homes, which the account guard asks: the binary wires the
// switcher's adapter (cmd/internal/wire/wire_cswap.go). Unwired, the guard
// refuses as unread (R9).
var AccountsAt func(dir string, homes func() []spec.ConfigHome) spec.Accounts //nolint:gochecknoglobals // the seam the binary wires, as UserLookup is

// accountsAt is AccountsAt, or nil while nothing wired it.
func accountsAt(dir string, homes func() []spec.ConfigHome) spec.Accounts {
	if AccountsAt == nil {
		return nil
	}
	return AccountsAt(dir, homes)
}
