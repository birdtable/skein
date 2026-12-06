package hook

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sessionStart is app/hooks's SessionStart at the edge: it hands in the
// brief and the process table, and writes the Reply through the runtime's
// Encode, nothing when it says nothing.
func sessionStart(in spec.Event, d Deps) {
	r := hooks.SessionStart(d.ctx(), in, d.started())
	if r.Brief == "" && len(r.Watch) == 0 && len(r.Path) == 0 {
		return
	}
	_ = d.reply(EvSessionStart, r) //nolint:errcheck // fails open
}

// started is d's stores with what a start reads beyond them filled where a
// caller left them unset: the brief this package gathers, the process
// table's start time and liveness, and the forge program's shim the build
// wired.
func (d Deps) started() hooks.Deps {
	h := d.Deps
	if h.Brief == nil {
		h.Brief = func(ctx context.Context, p *Project, agent string) string { return Brief(ctx, p, agent, d) }
	}
	if h.PIDStart == nil {
		h.PIDStart = proc.Start
	}
	if h.Alive == nil {
		h.Alive = proc.Alive
	}
	if c := spec.Wired.ForgeCLI(); h.Shim == nil && c != nil {
		h.Shim = c.Link
	}
	return h
}
