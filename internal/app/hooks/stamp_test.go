package hooks

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestStampRunAndConfig holds the stamp: every line a bound session spools
// carries the binding's run id and config hash, even after the agent's
// config moved on, and an unbound session's carry neither (R9).
func TestStampRunAndConfig(t *testing.T) {
	t.Parallel()
	bound := state.Binding{Project: "acme", Agent: "builder-2", SessionID: "s1", RunID: "01JDQ8Z4XKV3MW0000000000AA", Config: "c1"}
	cases := []struct {
		name        string
		env         Env
		binding     state.Binding
		readErr     error
		session     string
		run, config string
	}{
		{"a bound session carries its run and config", Env{Config: "c1"}, bound, nil, "s1", bound.RunID, "c1"},
		{"a changed config carries the binding's", Env{Config: "c2"}, bound, nil, "s1", bound.RunID, "c1"},
		{"another session's binding stamps neither", Env{Config: "c1"}, bound, nil, "s2", "", ""},
		{"an unreadable binding stamps neither", Env{Config: "c1"}, state.Binding{}, errors.New("unreadable"), "s1", "", ""},
		{"an instance of a kind stamps neither", Env{Config: "c1", InstanceOf: "builder"}, bound, nil, "s1", "", ""},
		{"a binding with no run says none", Env{}, state.Binding{SessionID: "s1"}, nil, "s1", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var dirs []paths.Dirs
			var got []event.Event
			env := c.env
			env.Project, env.Agent = "acme", "builder-2"
			d := Deps{Env: env, Dirs: paths.Dirs{State: "/state/of/the/run"},
				Record: func(_ paths.Dirs, e event.Event) error { got = append(got, e); return nil },
				Bound: func(dd paths.Dirs, _, _ string) (state.Binding, error) {
					dirs = append(dirs, dd)
					return c.binding, c.readErr
				},
				Bind: func(paths.Dirs, state.Binding) error { return nil }}
			ev := spec.Event{Kind: EvPostToolUse, Session: c.session, Tool: "Read", ToolUse: "t1"}
			if err := Record(context.Background(), ev, d); err != nil {
				t.Fatal(err)
			}
			if err := RecordKind(context.Background(), ev, "guard", nil, d); err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Fatalf("%d lines, want 2", len(got))
			}
			for _, l := range got {
				if l.RunID != c.run || l.ConfigVer != c.config {
					t.Errorf("%s line: run %q config %q, want %q %q", l.Kind, l.RunID, l.ConfigVer, c.run, c.config)
				}
			}
			for _, dd := range dirs {
				if dd != d.Dirs {
					t.Errorf("the binding was read under %+v, not the run's Dirs", dd)
				}
			}
		})
	}
}
