package cmd

// The watch's notices: the fleet's notice rows, which skein-engine keeps
// and a watch round reads and writes through its socket, the memory of who
// was told what.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineNotices is the client of the notices of skein-engine's socket in a
// state folder: nil reaches none, and a round then tells nothing.
var EngineNotices func(state string) spec.Notices //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// noticesUnder are the notices of skein-engine's socket in d's state
// folder, or, where none is wired, notices that say no engine answers.
func noticesUnder(d paths.Dirs) spec.Notices {
	if EngineNotices == nil {
		return noEngine{}
	}
	return EngineNotices(d.State)
}

// noEngine are the notices with no skein-engine wired to keep them.
type noEngine struct{}

func (noEngine) AddNotice(context.Context, spec.Notice) error { return spec.ErrEngineDown }
func (noEngine) PutNotice(context.Context, spec.Notice) error { return spec.ErrEngineDown }
func (noEngine) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	return nil, spec.ErrEngineDown
}

// errLine is err's line, "" for none.
func errLine(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
