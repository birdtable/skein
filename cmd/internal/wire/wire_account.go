package wire

// The switcher as the view reads it: cswap's files and every Claude config
// home on the machine, registered as the build's spec.ViewAccounts.

import "github.com/birdtable/skein/internal/adapters/account"

func wireAccount() {
	account.Wire()
}
