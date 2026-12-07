package statusread

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Events is a fleet's events as a spec.EventSource: the spool's lines, Lines,
// with the events only skein-engine's rows hold, for a fleet on the list
// List gives for skein's state folder State. Deadline is the longest it
// waits for the Engine, EngineDeadline when 0: a hook's is far shorter than
// a person's command's.
type Events struct {
	State string
	Lines spec.EventSource
	// KindLines, where set, is the spool's lines of one kind alone, each
	// other line passed over before it is decoded: OfKind reads them in
	// place of Lines.
	KindLines func(kind string) spec.EventSource
	List      func(state string) spec.FleetList
	Reads     func(state string) spec.EngineReads
	Deadline  time.Duration
}

// Between is project's events from from to to, of every kind.
func (s Events) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return s.OfKind(project, "", from, to)
}

// OfKind is the lines of project from from to to, with the rows of kind
// beside them, of every kind when "". The lines are of every kind, or of
// kind alone where KindLines is set; a reader checks each event's kind
// either way. An Engine that does not answer is in Behind, never Unread: the lines
// are still read, and a reader that holds on what is unread does not hold
// on it.
func (s Events) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	lines := s.Lines
	if kind != "" && s.KindLines != nil {
		lines = s.KindLines(kind)
	}
	rd, err := lines.Between(project, from, to)
	handed, lerr := OnList(s.List, s.State, project)
	if lerr != nil || !handed || s.Reads == nil {
		return rd, err
	}
	wait := s.Deadline
	if wait <= 0 {
		wait = EngineDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the EventSource port takes no context
	defer cancel()
	all, why := withEventRows(ctx, handed, rd.Events, func(ctx context.Context) ([]spec.SpoolEvent, error) {
		return s.Reads(s.State).EventsOfKind(ctx, project, kind, from, to)
	})
	if ctx.Err() != nil {
		why = fmt.Sprintf("skein-engine's event rows: no answer within %s", wait)
	}
	if why != "" {
		why += "; the events are the spool's alone"
		rd.Behind = append(rd.Behind, why)
	}
	rd.Events = all
	return rd, err
}

// Events is an event source.
var _ spec.EventSource = Events{}

// Wired is project's events from from to to as the build's spec.EventSource
// under d reads them, or the spool's alone where none is wired.
func Wired(d paths.Dirs, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return spool.Between(d, project, from, to)
	}
	return src.Between(project, from, to)
}
