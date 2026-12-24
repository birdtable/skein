package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// downLogLines is how many of the log's last lines a Stopped holds.
const downLogLines = 5

// Stopped is what is known of an Engine that is down.
type Stopped struct {
	How    string // one of spec's Ended words, "" where that is not known
	Log    []string
	Unread []string
}

// Down is what is known of the Engine where its unit is installed and its
// socket takes no call, and false where it answers or has no unit, which is
// read first: a machine that never had an Engine is asked nothing. It starts
// nothing, and what can't be read is said (R9).
func Down(ctx context.Context, door spec.EngineDoor, svc spec.Service, traces spec.EngineTraces) (Stopped, bool) {
	var s Stopped
	units, err := svc.Units()
	label := svc.EngineLabel()
	if err == nil && !slices.Contains(units, label) {
		return s, false
	}
	if !errors.Is(door.Up(ctx), spec.ErrEngineDown) {
		return s, false
	}
	unread := func(what string, err error) {
		if err != nil {
			s.Unread = append(s.Unread, what+": "+err.Error())
		}
	}
	unread("whether the Engine's unit is installed", err)
	job, err := svc.State(ctx, label)
	unread("how it stopped", err)
	if err == nil {
		s.How = job.Ended()
	}
	if last, ran, err := traces.LastStop(); err == nil && ran && last.Restart {
		s.How = spec.EndedByRestart // to the service it is a stop like any other
	}
	s.Log, err = traces.LogTail(downLogLines)
	unread("its log", err)
	return s, true
}

// Lines is s as status prints it under its word that the Engine is down.
func (s Stopped) Lines() []string {
	// when it was last up is a row of the machine's database, which only the Engine opens
	out := []string{"last up: not read, the Engine is down"}
	if s.How != "" {
		out = append(out, "how it stopped: "+s.How)
	}
	for _, l := range s.Log {
		out = append(out, "log: "+l)
	}
	for _, u := range s.Unread {
		out = append(out, "not read: "+u)
	}
	return out
}
