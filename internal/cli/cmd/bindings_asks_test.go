package cmd

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
)

// askedOf counts the Engine's binding asks by their kind: one agent's
// (Binding) and the fleet's list (Bindings).
type askedOf struct {
	rows      *bindingfake.Bindings
	one, list *atomic.Int64
}

func (c askedOf) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	c.one.Add(1)
	return c.rows.Binding(ctx, project, agent)
}

func (c askedOf) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	c.list.Add(1)
	return c.rows.Bindings(ctx, project)
}

func (c askedOf) PutBinding(ctx context.Context, b spec.Binding) error {
	return c.rows.PutBinding(ctx, b)
}

func (c askedOf) MoveBinding(ctx context.Context, project, from, to string) error {
	return c.rows.MoveBinding(ctx, project, from, to)
}

// bindingAsks is how many times one agent's binding and the fleet's list
// were asked of the Engine while run ran, on a roster of agents builders,
// each bound to a session of its own as a running fleet's are.
func bindingAsks(t *testing.T, agents int, run func(d paths.Dirs, file string) int) (one, list int64) {
	t.Helper()
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 60\n\n[agents]\n")
	for i := range agents {
		fmt.Fprintf(&b, "a%d = { kind = \"builder\", repo = \"me/acme\", start = \"on-demand\" }\n", i)
	}
	p := newProject(t, b.String())
	mem := &bindingfake.Bindings{}
	for i := range agents {
		if err := mem.PutBinding(t.Context(), spec.Binding{Project: "acme", Agent: fmt.Sprintf("a%d", i), SessionID: fmt.Sprintf("s-%d", i), At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var o, l atomic.Int64
	bound.Use(func(string) (spec.BindingRows, error) { return askedOf{rows: mem, one: &o, list: &l}, nil })
	t.Cleanup(func() { bound.Use(bindings.Rows) })
	out, code := capture(t, func() int { return run(envDirs(t), p.file) })
	if code > 1 { // 1 is a refusal said, served all the same
		t.Fatalf("%d agents: exit %d\n%s", agents, code, out)
	}
	return o.Load(), l.Load()
}

// A send, an up and the Engine's worker's watch round each read the
// fleet's bindings in lists, as many at 40 agents as at 10, and ask no
// agent's binding on its own: the Engine answers a list in one query, so
// none of the three asks it more as the roster grows.
//
// What it costs when this fails: the worker's round asks the Engine for
// every agent's binding on its own, a query each, and a send or an up
// that runs beside a round pays for it: at 40 agents, about 10,800 of the
// Engine's calls into C a round.
func TestASendAnUpAndAWatchRoundAskNoAgentsBindingAlone(t *testing.T) { //nolint:paralleltest // serial: it wires the program's bindings and swaps the dry run
	commands := []struct {
		name string
		run  func(d paths.Dirs, file string) int
	}{
		{"send", func(_ paths.Dirs, file string) int {
			return Send(SendOptions{File: file, Name: "a1", Text: "the tests are green"})
		}},
		{"up", func(d paths.Dirs, file string) int { return Up(d, PlanOptions{File: file}) }},
		{"watch round", func(d paths.Dirs, file string) int {
			fl, code := openFleet(d, file)
			if fl == nil {
				return code
			}
			st := StatusReport{dirs: d}
			for _, a := range fl.Roster.Agents {
				st.Agents = append(st.Agents, AgentStatus{Name: a.Name})
			}
			watchGather(context.Background(), fl.Roster, st, true, time.Time{}, time.Now())
			return 0
		}},
	}
	for _, c := range commands { //nolint:paralleltest // serial, as the test: each case wires the program's bindings and swaps the dry run
		t.Run(c.name, func(t *testing.T) {
			dryRun(t, true)
			few, fewList := bindingAsks(t, 10, c.run)
			many, manyList := bindingAsks(t, 40, c.run)
			if few != 0 || many != 0 {
				t.Errorf("%s asked an agent's binding alone %d times at 10 agents and %d at 40, want none", c.name, few, many)
			}
			if manyList > fewList {
				t.Errorf("%s asked for the fleet's bindings %d times at 10 agents and %d at 40", c.name, fewList, manyList)
			}
		})
	}
}
