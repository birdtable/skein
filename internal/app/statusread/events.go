package statusread

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Events is a fleet's events as a spec.EventSource: skein-engine's rows, as
// Reads gives them for skein's state folder State, and nothing else, for a
// fleet on the list List gives for State or with a database there. Deadline
// is the longest it waits for the Engine, when 0 EngineDeadline for one kind
// and everyKindDeadline for every kind: a hook's is far shorter than a
// person's command's.
type Events struct {
	State    string
	List     func(state string) spec.FleetList
	Reads    func(state string) spec.EngineReads
	Deadline time.Duration
}

// everyKindDeadline is the wait for the rows of every kind, which come in
// pages: tens of thousands take seconds on a loaded machine.
const everyKindDeadline = 15 * time.Second

// Between is project's events from from to to, of every kind.
func (s Events) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return s.OfKind(project, "", from, to)
}

// OfKind is the rows of project from from to to of kind, of every kind when
// "". A fleet the Engine is not asked for has none. An Engine that does not
// answer is in Unread, never no events (R5).
func (s Events) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	if s.Reads == nil {
		return spec.SpoolRead{}, errors.New(spec.EngineTitle + "'s event rows: this build reads none") //nolint:staticcheck // ST1005: it opens with a name
	}
	wait := s.Deadline
	switch {
	case wait > 0:
	case kind == "":
		wait = everyKindDeadline
	default:
		wait = EngineDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the EventSource port takes no context
	defer cancel()
	if !asked(ctx, s.List, s.State, project) {
		return spec.SpoolRead{}, nil
	}
	rows, err := within(ctx, wait, func(ctx context.Context) ([]spec.SpoolEvent, error) {
		return s.Reads(s.State).EventsOfKind(ctx, project, kind, from, to)
	})
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", wait)
	}
	if err != nil {
		return spec.SpoolRead{Unread: []string{spec.EngineTitle + "'s event rows: " + err.Error()}}, nil
	}
	return spec.SpoolRead{Events: rows}, nil
}

// Events is an event source.
var _ spec.EventSource = Events{}

// Wired is project's events from from to to as the build's spec.EventSource
// under d reads them: one not wired is an error, so what it holds is unread.
func Wired(d paths.Dirs, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return spec.SpoolRead{}, err
	}
	return src.Between(project, from, to)
}
