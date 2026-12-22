package orca

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restartOrca plays a restart of the machine on the stand-in.
func restartOrca(ctx context.Context, l *Launcher) error {
	return l.ask(ctx, &struct{}{}, "fake", "restart")
}

// tabsIn is the folder of every tab the stand-in shows.
func tabsIn(t *testing.T, dir string) []string {
	t.Helper()
	ts, err := filepath.Glob(filepath.Join(dir, "term", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// restarted is an agent started once, and the machine restarted under it.
func restarted(t *testing.T) (*Launcher, string) {
	t.Helper()
	dir := fakeOrca(t)
	l := launcher(t, dir)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if err := restartOrca(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	return l, dir
}

// An old tab something runs in, and one whose shell can't be read, are left
// as they are, and the start is refused, naming the tab.
//
// What it costs when this fails: skein ends what a person runs in that tab,
// or starts an agent beside a copy Orca brought back.
func TestAnOldTabInUseRefusesTheStart(t *testing.T) {
	for name, c := range map[string]struct {
		procs func(held) held
		fail  string
		want  string
	}{
		"a program in it": {procs: func(h held) held { h.child = "node.exe"; return h }, want: "runs in"},
		"no pid read":     {fail: "diagnostics", want: "unread"},
	} {
		t.Run(name, func(t *testing.T) {
			l, dir := restarted(t)
			if c.procs != nil {
				l.Procs = func() (spec.Processes, error) { return c.procs(held{dir: dir}), nil }
			}
			t.Setenv("SKEIN_FAKE_ORCA_FAIL", c.fail)
			_, err := l.Start(t.Context(), "acme", "builder-2", command())
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "acme_builder-2") {
				t.Errorf("Start: %v; want a refusal that says %q and names the tab", err, c.want)
			}
			if n := calls(t, dir, "terminal close"); n != 0 || calls(t, dir, "terminal create") != 1 {
				t.Errorf("%d closes, %d creates; want no close and the first create alone", n, calls(t, dir, "terminal create"))
			}
		})
	}
}

// A tab nobody opened since the restart is not in Orca's list and can't be
// closed: the start goes on, and the next one closes it once it was opened.
func TestATabNobodyOpenedIsClosedLater(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	l, dir := restarted(t)
	unopened := filepath.Join(tabsIn(t, dir)[0], "unopened")
	if err := os.WriteFile(unopened, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(tabsIn(t, dir)); n != 2 {
		t.Fatalf("%d tabs, want the old one and the new", n)
	}
	if err := os.Remove(unopened); err != nil {
		t.Fatal(err)
	}
	if err := l.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if n := len(tabsIn(t, dir)); n != 1 {
		t.Errorf("%d tabs after the next start, want 1", n)
	}
}

// A person's tab in the agent's folder, under its title, outlives a start
// after a restart: it has another tab id and leaf than skein recorded.
func TestAPersonsTabOutlivesTheRestart(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	dir := fakeOrca(t)
	l := launcher(t, dir)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "term", plant(t.Context(), t, spec.SessionName("acme", "builder-2")), orcaTabFile)
	tab, err := os.ReadFile(theirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := restartOrca(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, d := range tabsIn(t, dir) {
		b, err := os.ReadFile(filepath.Join(d, orcaTabFile))
		kept = kept || err == nil && string(b) == string(tab)
	}
	if n := len(tabsIn(t, dir)); !kept || n != 2 {
		t.Errorf("a person's tab kept: %v, %d tabs; want it and the agent's one", kept, n)
	}
}

const orcaTabFile = "tab"
