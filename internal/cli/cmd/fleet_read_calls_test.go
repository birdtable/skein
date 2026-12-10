package cmd

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
)

// callsOf counts the asks that reach the Engine's bindings.
type callsOf struct {
	rows *bindingfake.Bindings
	n    *atomic.Int64
}

func (c callsOf) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	c.n.Add(1)
	return c.rows.Binding(ctx, project, agent)
}

func (c callsOf) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	c.n.Add(1)
	return c.rows.Bindings(ctx, project)
}

// A fleet's read asks the Engine for the bindings in one call, whatever the
// roster's size, and an agent whose binding is not there is none while a
// list the Engine could not answer is unread for every agent.
//
// What it costs when this fails: every worker round and every status reads
// one binding a roster agent from the Engine, about 130 calls a second at a
// fleet of 40.
func TestAFleetReadAsksForTheBindingsInOneCall(t *testing.T) { //nolint:paralleltest // serial: it wires the bindings of the program
	for _, agents := range []int{2, 8} {
		var b strings.Builder
		b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 20\n\n[agents]\n")
		for i := range agents {
			fmt.Fprintf(&b, "a%d = { kind = \"builder\", repo = \"me/acme\" }\n", i)
		}
		p := newProject(t, b.String())
		var n atomic.Int64
		mem := &bindingfake.Bindings{}
		bound.Use(func(string) (spec.BindingRows, error) { return callsOf{rows: mem, n: &n}, nil })
		t.Cleanup(func() { bound.Use(bindings.Rows) })
		if err := mem.PutBinding(t.Context(), spec.Binding{Project: "acme", Agent: "a0", SessionID: "s-0", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatal(code)
		}
		fl.read(t.Context())
		if got := n.Load(); got != 1 {
			t.Errorf("%d agents: a read asked the Engine's bindings %d times, want 1", agents, got)
		}
	}
}

func (c callsOf) PutBinding(ctx context.Context, b spec.Binding) error {
	return c.rows.PutBinding(ctx, b)
}

func (c callsOf) MoveBinding(ctx context.Context, project, from, to string) error {
	return c.rows.MoveBinding(ctx, project, from, to)
}
