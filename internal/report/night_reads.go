package report

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sizesWait is the longest the report waits for the databases' sizes: an
// Engine that is stuck leaves them unread, never hung.
const sizesWait = 2 * time.Second

// errNoSizes is a read with no skein-engine wired or no state folder.
var errNoSizes = errors.New("no skein-engine is reached from here")

// SizesRead is the Engine's read of this machine's databases' sizes under a
// state folder, from since's day on.
type SizesRead func(state string) func(ctx context.Context, since time.Time) ([]spec.DatabaseSize, error)

// WithNight is in with the night's reads beside the events: the databases'
// sizes from the day before its start, through sizes under state, and the
// runtime's version, as version reports it. A read that fails says why, and
// leaves its line unread.
func (in Inputs) WithNight(ctx context.Context, sizes SizesRead, state string, version func(context.Context) (string, error)) Inputs {
	in.Sizes, in.SizesErr = nil, errNoSizes.Error()
	if sizes != nil && state != "" {
		c, cancel := context.WithTimeout(ctx, sizesWait)
		rows, err := sizes(state)(c, in.Since.AddDate(0, 0, -1))
		cancel()
		switch {
		case err != nil:
			in.SizesErr = err.Error()
		case rows == nil:
			in.Sizes, in.SizesErr = []spec.DatabaseSize{}, ""
		default:
			in.Sizes, in.SizesErr = rows, ""
		}
	}
	in.Runtime, in.RuntimeErr = "", "this build reads no runtime"
	if version != nil {
		v, err := version(ctx)
		switch v = strings.TrimSpace(v); {
		case err != nil:
			in.RuntimeErr = err.Error()
		case v == "":
			in.RuntimeErr = "the runtime reported no version"
		default:
			in.Runtime, in.RuntimeErr = v, ""
		}
	}
	return in
}
