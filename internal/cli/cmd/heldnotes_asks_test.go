package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// inboxTable is a fleet's inbox table held in this process, its reads
// counted: one agent's held notes (one) and the fleet's (all).
type inboxTable struct {
	mu       sync.Mutex
	notes    []spec.HeldNote
	one, all *atomic.Int64
}

func (c *inboxTable) HoldNote(_ context.Context, n spec.HeldNote) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	n.Seq = int64(len(c.notes) + 1)
	c.notes = append(c.notes, n)
	return nil
}

func (c *inboxTable) held(agent string) []spec.HeldNote {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []spec.HeldNote
	for _, n := range c.notes {
		if agent == "" || n.Agent == agent {
			out = append(out, n)
		}
	}
	return out
}

func (c *inboxTable) HeldNotes(_ context.Context, _, _, agent string) ([]spec.HeldNote, error) {
	c.one.Add(1)
	return c.held(agent), nil
}

func (c *inboxTable) FleetHeldNotes(context.Context, string, string) ([]spec.HeldNote, error) {
	c.all.Add(1)
	return c.held(""), nil
}

func (c *inboxTable) HandNotes(context.Context, string, string, string, []string, time.Time) error {
	return nil
}

func (c *inboxTable) DropNotes(_ context.Context, _, _, agent string, l spec.LetGo) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notes = slices.DeleteFunc(c.notes, func(n spec.HeldNote) bool { return n.Agent == agent && slices.Contains(l.IDs, n.ID) })
	return nil
}

// heldReads is how many times one agent's held notes and the fleet's list
// were read while run ran, on a roster of agents builders, each with a
// note held, as a busy fleet's are.
func heldReads(t *testing.T, agents int, run func(d paths.Dirs, file string) int) (one, all int64) {
	t.Helper()
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 60\n\n[agents]\n")
	for i := range agents {
		fmt.Fprintf(&b, "a%d = { kind = \"builder\", repo = \"me/acme\", start = \"on-demand\" }\n", i)
	}
	p := newProject(t, b.String())
	var o, a atomic.Int64
	rows := &inboxTable{one: &o, all: &a}
	inbox.Use(inbox.Rows{Open: func(string, string) (spec.InboxRows, error) { return rows, nil }, Machine: func() string { return "box" }, Now: time.Now})
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })
	t.Cleanup(inbox.Register()) // the inbox the build wires, which status's notes read through
	for i := range agents {
		if err := inbox.Post(t.Context(), envDirs(t), "acme", fmt.Sprintf("a%d", i), inbox.Note{ID: fmt.Sprintf("n-%d", i), At: time.Now(), From: "hub", Text: "the next ticket"}); err != nil {
			t.Fatal(err)
		}
	}
	o.Store(0)
	out, code := capture(t, func() int { return run(envDirs(t), p.file) })
	if code > 1 { // 1 is a refusal said, served all the same
		t.Fatalf("%d agents: exit %d\n%s", agents, code, out)
	}
	return o.Load(), a.Load()
}

// A send, an up, a status and the Engine's worker's watch round each read the
// agents' held notes from the fleet's list, as many lists at 40 agents as
// at 10, and no more reads of one agent's notes at 40 than at 10: a read
// asks the Engine for the fleet's inboxes once, not once an agent.
//
// What it costs when this fails: each read asks the Engine for every
// agent's held notes three or four times over, about 130 to 200 of its
// calls into C each, and a single send made about 130 such reads on a
// fleet of 40.
func TestASendAnUpAndAWatchRoundReadTheHeldNotesInOneList(t *testing.T) { //nolint:paralleltest // serial: it wires the program's inbox and swaps the dry run
	commands := []struct {
		name string
		run  func(d paths.Dirs, file string) int
	}{
		{"send", func(_ paths.Dirs, file string) int {
			return Send(SendOptions{File: file, Name: "a1", Text: "the tests are green"})
		}},
		{"up", func(d paths.Dirs, file string) int { return Up(d, PlanOptions{File: file}) }},
		{"status", func(d paths.Dirs, file string) int {
			_, code := ReadStatus(context.Background(), d, file)
			return code
		}},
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
	for _, c := range commands { //nolint:paralleltest // serial, as the test: each case wires the program's inbox and swaps the dry run
		t.Run(c.name, func(t *testing.T) {
			dryRun(t, true)
			few, fewAll := heldReads(t, 10, c.run)
			many, manyAll := heldReads(t, 40, c.run)
			t.Logf("%s: one agent's notes read %d times at 10 agents and %d at 40; the fleet's list %d and %d", c.name, few, many, fewAll, manyAll)
			if many > few {
				t.Errorf("%s read one agent's held notes %d times at 10 agents and %d at 40: the reads grow with the roster", c.name, few, many)
			}
			if manyAll > fewAll {
				t.Errorf("%s read the fleet's held notes %d times at 10 agents and %d at 40", c.name, fewAll, manyAll)
			}
		})
	}
}
