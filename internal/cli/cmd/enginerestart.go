package cmd

// A planned restart of the Engine, as those who meet it half way see it:
// what restarts it leaves a mark first, and a command that acts waits for it.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// MarkEngineRestart leaves the mark in the state folder that the Engine
// stops now to be started again, EndEngineRestart says in it that the restart
// that began then brought none up, and ClearEngineRestart takes it out;
// cmd/skein wires engineclient's. The Engine that comes up clears it itself.
var (
	MarkEngineRestart  func(state string, at time.Time) error //nolint:gochecknoglobals // the binary's wiring, as EngineDoor
	EndEngineRestart   func(state string, at time.Time) error //nolint:gochecknoglobals // the same
	ClearEngineRestart func(state string) error               //nolint:gochecknoglobals // the same
)

// restartWait is how long a command waits for an Engine that restarts, as long
// as a hook does.
var restartWait = hookask.Default().Restart //nolint:gochecknoglobals // a test moves it

// A restartMark is the mark of a restart that began at at; the zero one is
// none, of which nothing is said.
type restartMark struct {
	state string
	at    time.Time
}

// marksRestart leaves the mark in state. One that can't be written is said and
// stops nothing: the hooks then refuse as for a stopped Engine (R9).
func marksRestart(state string) restartMark {
	if MarkEngineRestart == nil || con.DryRun() {
		return restartMark{}
	}
	m := restartMark{state, time.Now()}
	if err := MarkEngineRestart(state, m.at); err != nil {
		con.Info("%s", con.Attn("tool calls won't wait for the restart: "+err.Error()))
	}
	return m
}

// notBack says that the restart ended the Engine and brought none up, so a
// call no longer waits for one and nothing reads it as a person's stop.
func (m restartMark) notBack() {
	if m.state != "" && EndEngineRestart != nil {
		sayUnmarked(EndEngineRestart(m.state, m.at))
	}
}

// notStopped takes the mark out: the restart ended no Engine.
func (m restartMark) notStopped() {
	if m.state != "" {
		clearsRestart(m.state)
	}
}

// clearsRestart takes a restart's mark out of state, where there is one.
func clearsRestart(state string) {
	if ClearEngineRestart != nil {
		sayUnmarked(ClearEngineRestart(state))
	}
}

func sayUnmarked(err error) {
	if err != nil {
		con.Info("%s", con.Attn(err.Error()))
	}
}

// OutwaitsRestart waits, up to restartWait, for an Engine that was stopped
// to be started again, and is 0 once it answers or where none restarts: one
// that is only down is the command's to start or refuse, as ever. One still
// away is a refusal that is safe to try again. A command that acts asks it
// before its roster is resolved, since the Engine keeps the registry that
// names it.
func OutwaitsRestart(ctx context.Context, state string) int {
	if EngineTraces == nil || EngineDoor == nil || state == "" || !EngineTraces(state).Restarting(time.Now()) {
		return 0
	}
	err := EngineDoor(state).Await(ctx, time.Now().Add(restartWait))
	if !errors.Is(err, spec.ErrEngineDown) || !EngineTraces(state).Restarting(time.Now()) {
		return 0
	}
	return ending.As(ending.NotReady, ui.End(ui.Refused(fmt.Sprintf(
		"skein's Engine is restarting and didn't answer in %d s, so nothing was done. Nothing needs starting: try again in a minute (%s)",
		int(restartWait/time.Second), words.ReasonLineOf(reasons.CauseEngineRestarting)))))
}
