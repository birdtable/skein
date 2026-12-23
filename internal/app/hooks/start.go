package hooks

import (
	"context"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SessionStart records the start with what it binds the agent to, which
// the Engine keeps as the agent's binding as it takes the start in
// (BindAtStart), and hands back the brief and the files the session is to
// watch. It reads no binding: the brief shows none, and a start costs no
// call to the Engine beyond its event's. An empty Reply says nothing; the
// edge writes the rest through the runtime's Encode. Each store fails open
// (R9): a line that can't be written is dropped, and the brief is still
// given.
func SessionStart(ctx context.Context, ev spec.Event, d Deps) spec.Reply {
	data := d.startData(ev)
	var p *Project
	perr := errNoLoad
	if d.Load != nil {
		p, perr = d.Load(d.Env.Project)
	}
	if perr == nil && holdsAwake(p.Tree.Machine) && d.Awake != nil && d.Env.PID > 0 {
		data["awake"] = d.holdAwake(ev.Source)
	}
	_ = d.recordStart(ev, data) //nolint:errcheck // fails open
	var r spec.Reply
	if perr == nil && d.Brief != nil {
		r.Brief = d.Brief(ctx, p, d.Env.Agent)
	}
	if perr != nil && d.Env.Project != "" {
		// a skein session whose roster can't be read says so, with why, and
		// not a silence that looks like no brief to give (R5)
		r.Brief = "roster          " + perr.Error() + "\n"
	}
	// a project skein can't read is briefed on nothing, but its inbox is
	// still watched: the path needs no config, and a session that does not
	// watch it never wakes for a note (#290)
	r.Watch = d.watched()
	r.Path = d.shimPath()
	return r
}

// holdsAwake is whether machine.toml's hold_awake keeps the machine awake
// while a session works: the machine file the tree read says so, and no
// machine.toml holds nothing.
func holdsAwake(m *roster.Machine) bool { return roster.MachineOf(m).Awake() }

// holdAwake is the session's hold on idle sleep, as its start's source
// leaves it: a /clear or a compaction keeps the process whose own start made
// the hold, which lasts while that process runs, so it is kept and no second
// one is made.
func (d Deps) holdAwake(source string) string {
	if source == "clear" || source == "compact" {
		return spec.AwakeKept
	}
	return d.Awake(d.Env.PID)
}

// startData is what a start's event says from the event and the session's
// environment alone.
func (d Deps) startData(ev spec.Event) map[string]any {
	data := map[string]any{"source": ev.Source, "transcript": ev.Transcript}
	if ev.Model != "" {
		data["model"] = ev.Model
	}
	for k, v := range map[string]string{startConfig: d.Env.Config, startHome: d.Env.Home, startAccount: d.Env.Account, startAccountBy: d.Env.AccountBy} {
		if v != "" {
			data[k] = v
		}
	}
	return data
}

// The keys of a start's data the binding is made from, beside its source
// and transcript.
const (
	startConfig    = "config"
	startHome      = "home"
	startAccount   = "account"
	startAccountBy = "account_by"
)

// recordStart records the start's line: it carries the run its launch
// passed and its config's hash, and its process's start time, which the
// binding keeps; a session started as an instance of a kind binds nothing,
// and stamps nothing.
func (d Deps) recordStart(ev spec.Event, data map[string]any) error {
	if d.Record == nil || !d.Env.Skein() {
		return nil
	}
	var s stamps
	if d.Env.InstanceOf == "" {
		s = stamps{run: d.Env.Run, config: d.Env.Config}
	}
	e := line(ev, event.SessionStart, data, s, d)
	if e.Proc != nil && d.PIDStart != nil {
		if start, err := d.PIDStart(e.Proc.PID); err == nil {
			e.Proc.Start = start
		}
	}
	return d.Record(d.Dirs, e)
}

// shimPath is the folder the forge program's shim is in for the session's
// agent, made where it is missing, which the start puts first on the
// session's PATH so each call of the forge is counted; none for a
// session of no agent, or where the shim cannot be made, whose calls then
// run uncounted.
func (d Deps) shimPath() []string {
	if d.Shim == nil || d.Env.Project == "" || d.Env.Agent == "" {
		return nil
	}
	dir, err := d.Dirs.Shims(d.Env.Project, d.Env.Agent)
	if err != nil || d.Shim(dir) != nil {
		return nil
	}
	return []string{dir}
}

// watched are the paths of d's watchers that can be read.
func (d Deps) watched() []string {
	var watch []string
	for _, w := range d.Watchers {
		if path, err := w.Path(d.Env.Project, d.Env.Agent); err == nil {
			watch = append(watch, path)
		}
	}
	return watch
}

// BindAtStart is the binding the Engine keeps for the start e, as it takes
// e in, over old, the agent's binding then, read with err; put is false
// where old is kept, and note says why, or what the new binding kept of old,
// "" for nothing. A start that is no agent's (an instance of a kind, or one
// that names no agent or session) binds nothing. Kept are: a binding a later
// start of another session made, as a start sent late after the Engine was
// down (R5: the binding there is newer, so it stays), and one adopt made
// while its process may still run in another process than e's. A
// resume keeps old's run, as after a park; a session that starts again keeps
// counting its steps, none of them open; and a session adopt --closed bound
// goes on resuming by its transcript's path. A binding that can't be
// read is no reason to keep one: the start binds.
func BindAtStart(e spec.SpoolEvent, old spec.Binding, err error, alive spec.Liveness) (b spec.Binding, put bool, note string) {
	if e.Kind != event.SessionStart || e.InstanceOf != "" || e.Project == "" || e.Agent == "" || e.Session == "" {
		return spec.Binding{}, false, ""
	}
	b = spec.Binding{Schema: bound.Schema, Project: e.Project, Agent: e.Agent, SessionID: e.Session, Transcript: e.Str("transcript"),
		Cwd: e.Cwd, Source: e.Str("source"), Config: e.ConfigVer, Home: e.Str(startHome), Account: e.Str(startAccount),
		AccountBy: e.Str(startAccountBy), RunID: e.RunID, At: e.TS.UTC()}
	if b.Config == "" {
		b.Config = e.Str(startConfig)
	}
	pid := 0
	if e.Proc != nil && e.Proc.PID > 0 {
		pid = e.Proc.PID
		b.PID, b.PIDStart = &pid, e.Proc.Start
	}
	if err != nil {
		return b, true, ""
	}
	switch {
	case old.SessionID != e.Session && e.TS.Before(old.At):
		return spec.Binding{}, false, "kept: session " + old.SessionID + " was bound after this start"
	case alive != nil && state.Kept(old, pid, alive):
		return spec.Binding{}, false, "kept: imported session " + old.SessionID + " still runs"
	}
	if b.Source == "resume" && old.RunID != "" {
		b.RunID = old.RunID
	}
	if old.SessionID == e.Session {
		b.Step = old.Step
		if old.Source == bound.SourceAdoptClosed && old.Transcript != "" {
			b.Source, b.Transcript = old.Source, old.Transcript
			note = "resumes by the transcript import --closed named"
		}
	}
	return b, true, note
}
