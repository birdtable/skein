package spool

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// The machine scope: an event an adapter records with no project, a skein.edge kind,
// goes to <state>/_machine/events as a project's goes to its own folder, one whole line each,
// written under the day file's lock, however many write at once; and no project's spool is
// touched.
//
// What it costs when this fails: what the process table, the machine's memory or the
// launcher's list say has nowhere to go, or two writers tear each other's lines.
func TestMachineScope(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := MachineDir(hereDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if root := hereDirs(t).State; dir != filepath.Join(root, Machine, "events") || !strings.HasPrefix(dir, state) {
		t.Fatalf("the machine scope's folder is %s, want <state>/_machine/events", dir)
	}
	var wg sync.WaitGroup
	for w := range 10 {
		wg.Go(func() {
			for i := range 20 {
				e := Event{Kind: EdgePrefix + "proc", Src: "skein", TS: at.Add(time.Duration(w*20+i) * time.Millisecond),
					Data: map[string]any{"pid": w*20 + i, "note": strings.Repeat("x", 200)}}
				if err := AppendMachine(hereDirs(t), e); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	b, err := os.ReadFile(Day(dir, at)) //nolint:gosec // the test's own state
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 200 {
		t.Fatalf("%d lines, want 200", len(lines))
	}
	for _, l := range lines {
		if e, err := Parse([]byte(l)); err != nil || e.Project != "" || !strings.HasPrefix(e.Kind, EdgePrefix) {
			t.Fatalf("a torn or foreign line %q: %v", l, err)
		}
	}
	if st, err := os.Stat(Day(dir, at)); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the machine's day file: %v %v", st, err)
	}
	if err := AppendMachine(hereDirs(t), Event{Project: "acme", Kind: EdgePrefix + "proc", Src: "skein"}); err == nil {
		t.Error("the machine scope took a project's event")
	}
	if acme, _ := Dir(hereDirs(t), "acme"); dirHasFiles(acme) {
		t.Error("a machine event reached a project's spool")
	}
}

func dirHasFiles(dir string) bool {
	ents, err := os.ReadDir(dir)
	return err == nil && len(ents) > 0
}

// The machine scope's name is reserved: a project called _machine is refused, by Dir,
// by Append and so by Between, each saying the folder is the machine scope's; an ordinary
// project is not. (The registry refuses to register the name too: internal/registry's
// TestTheMachineScopesNameIsNoProjects.)
//
// What it costs when this fails: a project called _machine writes into the machine scope's
// spool folder, and its events and the machine's are read as one.
func TestReservedName(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, c := range []struct {
		name string
		do   func() error
	}{
		{"Dir", func() error { _, err := Dir(hereDirs(t), Machine); return err }},
		{"Append", func() error {
			return Append(hereDirs(t), Event{Project: Machine, Kind: TurnStart, Src: "hook", TS: at})
		}},
		{"Between", func() error { _, err := Between(hereDirs(t), Machine, at, at.Add(time.Hour)); return err }},
	} {
		if err := c.do(); !errors.Is(err, ErrReserved) || !strings.Contains(err.Error(), "machine scope") {
			t.Errorf("%s of a project called %s: %v, want the machine scope's refusal", c.name, Machine, err)
		}
	}
	if _, err := Dir(hereDirs(t), "acme"); err != nil {
		t.Errorf("an ordinary project is refused: %v", err)
	}
	if err := Append(hereDirs(t), Event{Project: "acme", Kind: TurnStart, Src: "hook", TS: at}); err != nil {
		t.Errorf("an ordinary project's event is refused: %v", err)
	}
}

// The index feeder reads the machine scope's days as it reads a project's: Days lists
// them, Feed notes the same events from the same lines, and a second feed notes nothing more.
//
// What it costs when this fails: the machine's edge events are written and never indexed, so
// nothing that reads the index sees them.
func TestFeedMachineScope(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	b := spoolDay(t)
	project := t.TempDir()
	write(t, filepath.Join(project, "2026-10-21.jsonl"), b)
	machine, err := MachineDir(hereDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(machine, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(machine, "2026-10-21.jsonl"), b)
	if days, err := Days(machine); err != nil || len(days) != 1 {
		t.Fatalf("Days of the machine scope: %v %v", days, err)
	}
	p, m := newStore(), newStore()
	fed(t, p, project)
	fed(t, m, machine)
	if len(m.events) == 0 || !reflect.DeepEqual(kinds(m.events), kinds(p.events)) {
		t.Errorf("the machine scope fed %q, a project %q", kinds(m.events), kinds(p.events))
	}
	n := len(m.events)
	fed(t, m, machine)
	if len(m.events) != n {
		t.Errorf("a second feed of the machine scope noted %d more", len(m.events)-n)
	}
}

// #3539: an append under a context writes as one without, in either scope,
// the machine's still refusing a project's event, and a context already
// ended still writes. (The end would matter only while another process
// holds the day file's lock, which appendLineContext waits out under
// appendWait alone.)
//
// What it costs when this fails: an arm that a ctrl-C or a deadline ended
// leaves no edge event, so the record says nothing of the call that broke.
func TestAnAppendUnderAnEndedContextIsWritten(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := AppendMachineContext(ctx, hereDirs(t), Event{Kind: EdgePrefix + "hatch", Src: "edges", TS: at}); err != nil {
		t.Fatalf("the machine scope: %v", err)
	}
	if err := AppendContext(ctx, hereDirs(t), Event{Project: "acme", Kind: EdgePrefix + "hatch", Src: "edges", TS: at}); err != nil {
		t.Fatalf("a project: %v", err)
	}
	if err := AppendMachineContext(ctx, hereDirs(t), Event{Project: "acme", Kind: EdgePrefix + "hatch", Src: "edges"}); err == nil {
		t.Error("the machine scope took a project's event")
	}
	for _, project := range []string{Machine, "acme"} {
		dir, err := Dir(hereDirs(t), project)
		if project == Machine {
			dir, err = MachineDir(hereDirs(t))
		}
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(Day(dir, at)); err != nil || strings.Count(string(b), "\n") != 1 {
			t.Errorf("%s's day file: %q %v, want one line", project, b, err)
		}
	}
}
