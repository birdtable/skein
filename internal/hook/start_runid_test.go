package hook

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SessionStart writes the run id the launch passed in
// SKEIN_RUN into the binding, and none when the launch passed none: unread,
// never a made-up id. A resume, as after a park, keeps the run the
// binding already holds; a resume with none held takes the launch's.
//
// What it costs when this fails: a stop or a park, each in another process,
// reads no run for the session it closes, or a run that was never started.
func TestBindingRunIDFromTheLaunch(t *testing.T) {
	const start = `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup"}`
	const resume = `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"resume"}`
	if got := EnvFrom(func(k string) string { return map[string]string{EnvRun: "01JDQ8Z4XKV3MW0000000000AA"}[k] }).Run; got != "01JDQ8Z4XKV3MW0000000000AA" {
		t.Errorf("SKEIN_RUN read as %q", got)
	}
	for _, c := range []struct {
		name, input, passed string
		held                *state.Binding
		want                string
	}{
		{"a start with a run", start, "01JDQ8Z4XKV3MW0000000000AA", nil, "01JDQ8Z4XKV3MW0000000000AA"},
		{"a start with none: unread", start, "", nil, ""},
		{"a resume keeps the run it holds", resume, "01JDQ9000000000000000000BB", &state.Binding{SessionID: "8e849c56", RunID: "01JDQ8Z4XKV3MW0000000000AA"}, "01JDQ8Z4XKV3MW0000000000AA"},
		{"a resume with none held takes the launch's", resume, "01JDQ9000000000000000000BB", &state.Binding{SessionID: "8e849c56"}, "01JDQ9000000000000000000BB"},
		{"a resume with neither: unread", resume, "", &state.Binding{SessionID: "8e849c56"}, ""},
	} {
		x := newFixture(t, "hub", "building")
		x.d.Env.Run = c.passed
		x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) {
			if c.held == nil {
				return state.Binding{}, errors.New("no binding")
			}
			return *c.held, nil
		}
		x.run("SessionStart", "", c.input)
		if len(x.bindings) != 1 || x.bindings[0].RunID != c.want {
			t.Errorf("%s: %+v, want runId %q", c.name, x.bindings, c.want)
		}
	}
}

// The hook's own process reads and writes no binding: SessionStart asks
// the Engine nothing beyond its event's send, and its event carries what
// the Engine binds the agent to as it takes the start in: the run the launch
// passed, the config's hash, the home and the account, and the process.
//
// What it costs when this fails: a session's start makes a second call to
// the Engine, which the hook's p99 pays on every start, or binds the agent
// to less than its launch said.
func TestTheHooksOwnProcessReadsNoBinding(t *testing.T) { //nolint:paralleltest // serial: its fixture sets XDG_STATE_HOME and XDG_DATA_HOME
	if m := Machine(fixtureDirs()); m.Bind != nil || m.Bound != nil {
		t.Error("the hook's own process is wired to read or write the binding")
	}
	x := newFixture(t, "hub", "building")
	x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) {
		t.Error("SessionStart read the binding")
		return state.Binding{}, errors.New("unread")
	}
	x.d.Bind = func(paths.Dirs, state.Binding) error { t.Error("SessionStart wrote the binding"); return nil }
	x.d.Record = func(_ paths.Dirs, e spec.SpoolEvent) error { x.events = append(x.events, e); return nil }
	x.d.Env.Run, x.d.Env.Home, x.d.Env.Account, x.d.Env.AccountBy, x.d.Env.PID = "01JDQ8Z4XKV3MW0000000000AA", "work", "work", bound.AccountByCommand, 4242
	x.d.PIDStart = func(int) (string, error) { return "Wed Dec  9 06:00:00 2026", nil }
	x.run("SessionStart", "", `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup"}`)
	if len(x.events) != 1 {
		t.Fatalf("recorded %v, want the start alone", x.kinds())
	}
	e := x.events[0]
	if e.RunID != "01JDQ8Z4XKV3MW0000000000AA" || e.ConfigVer != "3f2a9c1d0e4b" || e.Str("home") != "work" || e.Str("account") != "work" ||
		e.Str("account_by") != bound.AccountByCommand || e.Proc == nil || e.Proc.PID != 4242 || e.Proc.Start != "Wed Dec  9 06:00:00 2026" {
		t.Errorf("the start's event does not carry what it binds: %+v", e)
	}
}
