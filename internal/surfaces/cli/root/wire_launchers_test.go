package root

// The launchers the command tree's tests start agents on, tmux and Superset,
// registered as cmd/skein's wire_tmux.go and wire_superset.go register them
// (#787, #782, #783).

import (
	"errors"

	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	if err := errors.Join(tmux.Register(spec.Wired), superset.Register(spec.Wired)); err != nil {
		panic(err)
	}
}
