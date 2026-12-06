package lifecycle

// The runtime part of a start's configuration version (#1782): the runtime's
// version as the runtime reports it through its port, so a new runtime release
// moves the version's id. A probe that fails, or answers nothing, reads as
// unread, never as "" and never as a guess (R5).

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Unread is the version of a runtime whose version could not be read.
const Unread = "unread"

// RuntimeVersion is rt's part of the version inputs: its name and the version
// its Detect reports, or Unread when Detect fails or reports none.
func RuntimeVersion(ctx context.Context, rt spec.Runtime) roster.Runtime {
	part := roster.Runtime{Name: rt.Name(), Version: Unread}
	if info, err := rt.Detect(ctx); err == nil {
		if v := strings.TrimSpace(info.Version); v != "" {
			part.Version = v
		}
	}
	return part
}
