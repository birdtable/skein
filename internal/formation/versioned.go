package formation

import (
	"os"

	"github.com/birdtable/skein/internal/kernel/retain"
)

// ReadVersioned is the skein.toml at path, parsed, and its version as a
// sweep's ledger line names it.
func ReadVersioned(path string) (*Formation, string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a registered roster
	if err != nil {
		return nil, "", err
	}
	f, err := Parse(path, b)
	if err != nil {
		return nil, "", err
	}
	return f, retain.Version(b), nil
}
