package machine

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// ViewAddr is machine.toml's view_addr, where Skein Web answers: "" where
// it sets none, there is no machine.toml or its place is not known, and an
// error where the file is there and does not read.
func ViewAddr(d paths.Dirs) (string, error) {
	p, err := ConfigPath(d)
	if err != nil {
		return "", nil //nolint:nilerr // no place for machine.toml is no view_addr, as with no file
	}
	c, err := ReadConfig(p)
	if errors.Is(err, ErrNoConfig) {
		return "", nil
	}
	return c.ViewAddr, err
}
