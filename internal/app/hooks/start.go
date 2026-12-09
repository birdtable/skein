package hooks

import (
	"context"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SessionStart writes the binding, records the start with its config hash,
// and hands back the brief and the files the session is to watch. An empty
// Reply says nothing; the edge writes the rest through the runtime's
// Encode. Each store fails open (R9): a binding or a line that can't be
// written is dropped, and the brief is still given.
func SessionStart(ctx context.Context, ev spec.Event, d Deps) spec.Reply {
	data := d.startData(ev)
	d.bind(ev, data)
	var p *Project
	perr := errNoLoad
	if d.Load != nil {
		p, perr = d.Load(d.Env.Project)
	}
	if perr == nil && holdsAwake(p.Tree.Machine) && d.Awake != nil && d.Env.PID > 0 {
		data["awake"] = d.holdAwake(ev.Source)
	}
	_ = RecordKind(ctx, ev, event.SessionStart, data, d) //nolint:errcheck // fails open
	var r spec.Reply
	if perr == nil && d.Brief != nil {
		r.Brief = d.Brief(ctx, p, d.Env.Agent)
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
func holdsAwake(m spec.MachineFile) bool {
	a, ok := m.(interface{ Awake() bool })
	return ok && a.Awake()
}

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
	if d.Env.Config != "" {
		data["config"] = d.Env.Config
	}
	return data
}

// shimPath is the folder the forge program's shim is in for the session's
// agent, made where it is missing, which the start puts first on the
// session's PATH so each call of the forge is counted (#3586); none for a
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

// bind writes the binding of the session ev starts, unless an adopted
// session still holds the agent, and says in data what it kept.
func (d Deps) bind(ev spec.Event, data map[string]any) {
	b := bound.Binding{Project: d.Env.Project, Agent: d.Env.Agent, SessionID: ev.Session, Transcript: ev.Transcript,
		Cwd: ev.Cwd, Source: ev.Source, Config: d.Env.Config, Home: d.Env.Home, Account: d.Env.Account, AccountBy: d.Env.AccountBy, RunID: d.Env.Run, At: now(d).UTC()}
	b.RunID = d.runID(ev, b.RunID)
	if d.Env.PID > 0 {
		pid := d.Env.PID
		b.PID = &pid
		if d.PIDStart != nil {
			if start, err := d.PIDStart(pid); err == nil {
				b.PIDStart = start
			}
		}
	}
	if d.Bound != nil {
		// A session adopt --closed bound resumes by its transcript's path,
		// and keeps doing so: a resume by id looks in the active home only,
		// so the second start would not find it (B-494).
		if old, err := d.Bound(d.Dirs, d.Env.Project, d.Env.Agent); err == nil && old.SessionID == ev.Session {
			// a resumed session goes on counting its steps, none of them open
			b.Step = old.Step
			if old.Source == bound.SourceAdoptClosed && old.Transcript != "" {
				b.Source, b.Transcript = old.Source, old.Transcript
				data["binding"] = "resumes by the transcript adopt --closed named"
			}
		}
	}
	if d.Bind != nil && d.Env.InstanceOf == "" {
		if old, ok := d.adopted(); ok {
			// The adopted session still runs: this one, a second process
			// as the same agent, does not take it from whoever adopted it
			// (B-461).
			data["binding"] = "kept: adopted session " + old.SessionID + " still runs"
		} else {
			_ = d.Bind(d.Dirs, b) //nolint:errcheck // fails open
		}
	}
}

// runID is the run a session belongs to: the one its binding already holds
// when it resumes, as after a park, else what the launch passed, "" for
// none (unread, never a made-up id).
func (d Deps) runID(ev spec.Event, passed string) string {
	if ev.Source != "resume" || d.Bound == nil {
		return passed
	}
	if old, err := d.Bound(d.Dirs, d.Env.Project, d.Env.Agent); err == nil && old.RunID != "" {
		return old.RunID
	}
	return passed
}

// adopted is the agent's binding when adopt wrote it and its process may
// still run in another process than this session's (state.Kept).
// With no reader of liveness it is never kept: the start binds.
func (d Deps) adopted() (bound.Binding, bool) {
	if d.Bound == nil || d.Alive == nil {
		return bound.Binding{}, false
	}
	old, err := d.Bound(d.Dirs, d.Env.Project, d.Env.Agent)
	if err != nil {
		return bound.Binding{}, false
	}
	return old, state.Kept(old, d.Env.PID, d.Alive)
}
