package spool

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Source is the spool under Dirs as a spec.EventSource: what cmd/skein
// hands a package that reads events, as it hands it a RunSource, so the
// package never imports this one (D1).
type Source struct {
	Dirs paths.Dirs
}

// Between is Between under s's folders.
func (s Source) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return Between(s.Dirs, project, from, to)
}

// The spool is an event source.
var _ spec.EventSource = Source{}

// A KindSource is the spool under Dirs as an event source of Kind's lines
// alone (BetweenOfKind), for a reader of one kind on a busy day.
type KindSource struct {
	Dirs paths.Dirs
	Kind string
}

// Between is BetweenOfKind of s's kind under its folders.
func (s KindSource) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return BetweenOfKind(s.Dirs, project, s.Kind, from, to)
}

// The spool of one kind is an event source.
var _ spec.EventSource = KindSource{}

// Register wires the spool as the build's spec.EventSource under each state
// folder, and as its record of an event (spec.SpoolAppend): the Orchestrator's round
// and its watch step read it there, and that step records its notices
// there. The restore puts both back.
func Register() func() {
	read := spec.RegisterEvents(func(state string) spec.EventSource { return Source{Dirs: paths.Dirs{State: state}} })
	write := spec.RegisterSpoolAppend(func(ctx context.Context, state string, events spec.EngineEvents, e spec.SpoolEvent) error {
		return Send(ctx, events, paths.Dirs{State: state}, e)
	})
	return func() { write(); read() }
}
