package superset

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fakeSuperset points SKEIN_SUPERSET at the fake in testdata, with a state
// folder of the test's own, and returns that folder.
func fakeSuperset(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, t.TempDir(), "superset")
	dir := t.TempDir()
	t.Setenv("SKEIN_SUPERSET", p)
	t.Setenv("SKEIN_FAKE_SUPERSET_DIR", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	return dir
}

func calledSuperset(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Under go test the superset runner never reaches the machine's Superset:
// without SKEIN_SUPERSET it refuses, a relative one is refused, and it runs
// nothing but superset.
//
// What it costs when this fails: a test run makes or archives a real
// workspace in the developer's Superset, beside a working agent's.
func TestTheRunnerNeverRunsTheMachinesSupersetInATest(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SKEIN_SUPERSET", "")
	if _, err := Exec(ctx, []string{"superset", "snapshot", "--json"}); !errors.Is(err, ErrSupersetInTest) {
		t.Errorf("no SKEIN_SUPERSET: %v", err)
	}
	t.Setenv("SKEIN_SUPERSET", "fake/superset")
	if _, err := Exec(ctx, []string{"superset", "snapshot"}); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("relative: %v", err)
	}
	for _, argv := range [][]string{nil, {"tmux", "ls"}, {"sh", "-c", "true"}} {
		if _, err := Exec(ctx, argv); !errors.Is(err, ErrNotSuperset) {
			t.Errorf("%v: %v", argv, err)
		}
	}
}

// count is a reading of n, for a Settled.
func count(n int) *int { return &n }

// settled is an agent stood down clean and pushed: what a Retire needs.
var settled = spec.Settled{Agent: "e2e", Dirty: count(0), Unpushed: count(0), StoodDown: true}

// moved is a variable that moves a folder of skein's on this system.
var moved = inherited()[1] //nolint:gochecknoglobals // read only

// envWords is what a line gives env: -u for each of unset and each variable
// that moves a folder of skein's and is not in set, then set, by name.
func envWords(t *testing.T, set map[string]string, unset ...string) string {
	t.Helper()
	for _, k := range inherited()[1:] { // after PATH
		if _, ok := set[k]; !ok {
			unset = append(unset, k)
		}
	}
	var words []string
	for _, k := range slices.Sorted(slices.Values(unset)) {
		words = append(words, "-u", k)
	}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		words = append(words, k+"="+set[k])
	}
	line, err := shell.Quote(shell.POSIX, words)
	if err != nil {
		t.Fatal(err)
	}
	return line
}

// A start whose own environment has none of the folders' variables unsets those
// that move skein's folders, and leaves the session the login's home, run
// folder and temporary folder.
//
// What it costs when this fails: an Engine that a service started, with no HOME
// or no TMPDIR, starts agents that have none either, and nothing in them finds
// its files.
func TestAStartLeavesTheLoginsHomeAndTemp(t *testing.T) {
	t.Parallel()
	l := &Launcher{Env: func(string) string { return "" }}
	line, err := l.line(t.Context(), spec.Command{Argv: []string{"claude"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(line)
	unset := func(k string) bool {
		i := slices.Index(words, k)
		return i > 0 && words[i-1] == "-u"
	}
	for _, k := range appdirs.Vars() {
		if moves := slices.Contains(inherited(), k); unset(k) != moves {
			t.Errorf("%s: unset is %v, and it moves a folder skein keeps: %v\n%s", k, unset(k), moves, line)
		}
	}
	if slices.Contains(inherited(), appdirs.HomeVar) || unset(appdirs.HomeVar) {
		t.Errorf("a start takes the home from the session: %s", line)
	}
}

// The Superset launcher against the fake: a start makes one tagged
// workspace on the project's checkout and records it, its session runs in
// a terminal of it with skein's line, List and State read it back, a close
// ends the terminal and keeps the workspace, the next start runs in the
// same workspace, and Retire archives it and forgets it.
//
// What it costs when this fails: skein loses the workspaces it made, makes
// a new one at every crash, or leaves every one behind after a clean stop.
func TestSupersetStartsListsClosesAndRetires(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir(), Env: func(k string) string {
		return map[string]string{"PATH": "/box/bin:/box/more", moved: "/s"}[k]
	}}
	h, err := s.Start(ctx, "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if h.Launcher != "superset" || h.Agent != "builder-2" || h.Key == "" {
		t.Fatalf("handle %+v", h)
	}
	c := calledSuperset(t, dir)
	for _, want := range []string{
		"projects list --local --json",
		"workspaces create --local --project a0000000-0000-4000-8000-000000000001 --name acme-builder-2 --tag skein:acme --checkout local --json",
		"terminals create --local --workspace " + h.Key + " --cwd /w/builder-2 --command exec env " + envWords(t, map[string]string{"PATH": "/box/bin:/box/more", "SKEIN_AGENT": "builder-2", "SKEIN_PROJECT": "acme", moved: "/s"}, "CLAUDE_CONFIG_DIR") + " sh -c 'umask g-w,o-w; exec \"$@\"' sh sh ",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in:\n%s", want, c)
		}
	}
	hs, err := s.List(ctx, "acme")
	if err != nil || len(hs) != 1 || hs[0].Key != h.Key || hs[0].Agent != "builder-2" {
		t.Fatalf("list: %v %+v", err, hs)
	}
	if other, err := s.List(ctx, "tidy"); err != nil || len(other) != 0 {
		t.Errorf("tidy's list: %v %+v", err, other)
	}
	all, err := s.ListAll(ctx)
	if err != nil || len(all) != 1 || all[0].Project != "acme" {
		t.Errorf("list all: %v %+v", err, all)
	}
	if hold, _, err := s.State(ctx, hs[0]); err != nil || hold.Is != spec.HoldHeld {
		t.Errorf("state: %v %v", hold.Is, err)
	}
	if err := s.Close(ctx, hs[0], time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, hs[0], time.Second); err != nil {
		t.Errorf("a second close: %v", err)
	}
	if hold, _, err := s.State(ctx, hs[0]); err != nil || hold.Is != spec.HoldGone {
		t.Errorf("after close: %v %v", hold.Is, err)
	}
	if all, _ := s.ListAll(ctx); len(all) != 0 {
		t.Errorf("a closed terminal counted for the machine cap: %+v", all)
	}
	again, err := s.Start(ctx, "acme", "builder-2", cmd)
	if err != nil || again.Key != h.Key {
		t.Fatalf("a second start made another workspace: %v %+v, first %s", err, again, h.Key)
	}
	if n := strings.Count(calledSuperset(t, dir), "workspaces create"); n != 1 {
		t.Errorf("%d workspaces made", n)
	}
	if err := s.Close(ctx, again, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Retire(ctx, "acme", again, spec.Settled{Agent: "builder-2", Dirty: count(0), Unpushed: count(0), StoodDown: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calledSuperset(t, dir), "workspaces archive "+h.Key+" --local --json") {
		t.Errorf("not archived:\n%s", calledSuperset(t, dir))
	}
	if hs, err := s.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("after retire: %v %+v", err, hs)
	}
	if _, err := os.Stat(filepath.Join(s.Records, "acme", "superset", "builder-2.json")); !os.IsNotExist(err) {
		t.Errorf("the record is left: %v", err)
	}
}

// A close closes the desktop's pane with its terminal, so stop,
// start, stop, start leaves one tab, showing the live terminal. A start
// closes the pane of an agent's terminal Superset lists as ended, and opens a
// tab for a terminal that runs with no pane. Where the panes can't be read, terminals
// close still ends the session.
//
// Superset 1.38's terminals create mostly opens no pane, so each case runs
// both ways: a start opens a tab for its terminal where create opened none.
//
// What it costs when this fails: every restart adds a dead tab to the
// agent's workspace, and a live session with no pane can't be seen.
func TestSupersetLeavesOneTabShowingTheLiveTerminal(t *testing.T) {
	t.Run("a create that opens a pane", func(t *testing.T) { oneTab(t, false) })
	t.Run("a create that opens none", func(t *testing.T) { oneTab(t, true) })
}

// oneTab is TestSupersetLeavesOneTabShowingTheLiveTerminal with Superset's
// terminals create opening a pane or, where nopane, none.
func oneTab(t *testing.T, nopane bool) {
	t.Helper()
	dir := fakeSuperset(t)
	if nopane {
		t.Setenv("SKEIN_FAKE_SUPERSET_NOPANE", "1")
	}
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	tabs := func(ws string) map[string]string {
		t.Helper()
		ps, err := s.panes(ctx, ws)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, p := range ps {
			m[p.ID] = p.Terminal
		}
		return m
	}
	only := func(what string, h spec.Handle) {
		t.Helper()
		term, _ := s.terminal(h)
		got := tabs(h.Key)
		if len(got) != 1 {
			t.Fatalf("%s: %d tabs, want one showing %s: %v", what, len(got), term, got)
		}
		for _, shown := range got {
			if shown != term {
				t.Errorf("%s: the tab shows %s, the session runs in %s", what, shown, term)
			}
		}
	}
	h, err := s.Start(ctx, "acme", "builder", cmd)
	if err != nil {
		t.Fatal(err)
	}
	only("the first start", h)
	for _, round := range []string{"the second", "the third"} {
		if err := s.Close(ctx, h, time.Second); err != nil {
			t.Fatal(err)
		}
		if got := tabs(h.Key); len(got) != 0 {
			t.Errorf("the stop before %s start left tabs: %v", round, got)
		}
		if h, err = s.Start(ctx, "acme", "builder", cmd); err != nil {
			t.Fatal(err)
		}
		only(round+" start", h)
	}

	// the agent ended by itself and Superset lists it so, and a running
	// terminal lost its pane: the next start mends both
	orphan := unTidy(t, s, h)
	if h, err = s.Start(ctx, "acme", "builder", cmd); err != nil {
		t.Fatal(err)
	}
	now, _ := s.terminal(h)
	got := tabs(h.Key)
	if len(got) != 2 {
		t.Errorf("after the mending start: %v, want a tab each for %s and %s", got, orphan, now)
	}
	for _, shown := range got {
		if shown != orphan && shown != now {
			t.Errorf("a tab shows %s, which no longer runs: %v", shown, got)
		}
	}

	// the desktop's panes unread: the terminal is closed all the same
	t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", "panes")
	if err := s.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	if live, _ := s.running(ctx, h.Key); live[now] {
		t.Errorf("with the panes unread, the session's terminal still runs:\n%s", calledSuperset(t, dir))
	}
}

// unTidy leaves h's workspace as a session that ended by itself does: its
// terminal listed as ended with its pane left, and another terminal running
// with no pane. It returns that terminal.
func unTidy(t *testing.T, s *Launcher, h spec.Handle) string {
	t.Helper()
	ctx := context.Background()
	term, _ := s.terminal(h)
	dead := filepath.Join(os.Getenv("SKEIN_FAKE_SUPERSET_DIR"), "ws", h.Key, "terms", term, "dead")
	if err := os.WriteFile(dead, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := s.Run(ctx, []string{"superset", "terminals", "create", "--local", "--workspace", h.Key, "--command", "sleep 9", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	orphan := strings.Split(strings.Split(string(out), `"terminalId":"`)[1], `"`)[0]
	ps, err := s.panes(ctx, h.Key)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Terminal == orphan {
			_, _ = s.Run(ctx, []string{"superset", "panes", "close", "--workspace", h.Key, "--pane", p.ID, "--keep-terminal"}) //nolint:errcheck // the fake
		}
	}
	return orphan
}

// A workspace is skein's only when the tag, the name and the
// record agree. One a person made with skein's tag and name, or one whose
// name was changed, is never listed, counted, reused or archived.
//
// What it costs when this fails: skein closes or archives a person's
// workspace, or runs an agent in one it did not make.
func TestSupersetNeverTakesAWorkspaceItDidNotMake(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	fake := os.Getenv("SKEIN_SUPERSET")
	byHand := exec.Command(fake, "workspaces", "create", "--local", "--project", "p", "--name", "acme-hub", "--tag", "skein:acme", "--checkout", "local", "--json") //nolint:gosec // the test's own fake
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	if hs, err := s.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("a hand-made workspace was listed: %v %+v", err, hs)
	}
	if all, err := s.ListAll(ctx); err != nil || len(all) != 0 {
		t.Errorf("a hand-made workspace was counted: %v %+v", err, all)
	}
	h, err := s.Start(ctx, "acme", "hub", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if h.Key == "00000000-0000-4000-8000-000000000001" {
		t.Error("the start ran in the hand-made workspace")
	}
	// A record whose workspace is renamed in Superset is no longer skein's.
	rec, _ := s.readRecord("acme", "hub")
	rec.Name = "acme-elsewhere"
	if err := os.WriteFile(filepath.Join(dir, "ws", h.Key, "name"), []byte("renamed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hs, _ := s.List(ctx, "acme"); len(hs) != 0 {
		t.Errorf("a renamed workspace was listed: %+v", hs)
	}
	if strings.Contains(calledSuperset(t, dir), "archive") {
		t.Error("something was archived")
	}
}

// Retire archives only a settled agent's workspace, and only one
// on the project's checkout: one on a worktree of its own would lose its
// folder, uncommitted work and all. And archive's answer is read back,
// never taken at its word.
//
// What it costs when this fails: a stop archives the workspace of an agent
// with work unsaved, deletes a folder, or says a workspace is archived
// while Superset still lists it.
func TestSupersetRetiresOnlyALocalCheckout(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	h, err := s.Start(ctx, "acme", "e2e", cmd)
	if err != nil {
		t.Fatal(err)
	}
	unsettled := spec.Settled{Agent: "builder-2", Dirty: count(3), Unpushed: count(2), StoodDown: true}
	if err := s.Retire(ctx, "acme", h, unsettled); !errors.Is(err, spec.ErrNotSettled) ||
		!strings.Contains(err.Error(), "builder-2 is dirty (3 files) and 2 commits unpushed: not retired") {
		t.Errorf("an unsettled retire: %v", err)
	}
	if err := lifecycle.Retire(ctx, s, "acme", h, spec.Settled{Agent: "e2e", Dirty: count(0), Unpushed: count(0)}); !errors.Is(err, spec.ErrNotSettled) || !strings.Contains(err.Error(), "e2e is not stood down") {
		t.Errorf("a retire with no stand-down: %v", err)
	}
	if err := lifecycle.Retire(ctx, s, "acme", h, spec.Settled{Agent: "e2e", StoodDown: true}); !errors.Is(err, spec.ErrNotSettled) ||
		!strings.Contains(err.Error(), "e2e is unread (its changes) and unread (what is unpushed): not retired") {
		t.Errorf("a retire on a reading not taken: %v", err)
	}
	if strings.Contains(calledSuperset(t, dir), "archive") {
		t.Fatal("an unsettled agent's workspace was archived")
	}
	if err := os.WriteFile(filepath.Join(dir, "ws", h.Key, "type"), []byte("worktree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Retire(ctx, "acme", h, settled); err == nil || !strings.Contains(err.Error(), "worktree") {
		t.Errorf("a worktree workspace: %v", err)
	}
	if strings.Contains(calledSuperset(t, dir), "archive") {
		t.Error("a worktree workspace was archived")
	}
	r := &recorder{answer: map[string]func() ([]byte, error){
		"superset workspaces list": func() ([]byte, error) {
			return []byte(`[{"id":"w1","name":"acme-e2e","type":"local","tags":"skein:acme"}]`), nil
		},
		"superset workspaces archive": func() ([]byte, error) { return []byte(`{"deleted":["w1"]}`), nil },
		"superset terminals list":     func() ([]byte, error) { return []byte(`{"sessions":[]}`), nil },
	}}
	liar := &Launcher{Run: r.run, Records: t.TempDir()}
	if err := liar.Retire(ctx, "acme", spec.NewHandle("superset", "e2e", "w1", nil), settled); err == nil || !strings.Contains(err.Error(), "still lists it") {
		t.Errorf("an archive that did not happen: %v", err)
	}
}

// The project id is the one [superset] project gives, as an id or a name,
// or the Superset project named as skein's project is; none, or two, of a
// name is refused before anything is made, saying how to fix it.
//
// What it costs when this fails: workspaces land in another project's
// sidebar, or a start fails with nothing a person can act on.
func TestSupersetFindsItsProject(t *testing.T) {
	ctx := context.Background()
	projects := func(body string) *recorder {
		return &recorder{answer: map[string]func() ([]byte, error){
			"superset projects list": func() ([]byte, error) { return []byte(body), nil },
		}}
	}
	two := `[{"id":"a1","name":"acme"},{"id":"a2","name":"acme"},{"id":"t1","name":"tidy"}]`
	if _, err := (&Launcher{Run: projects(two).run}).projectID(ctx, "acme"); err == nil || !strings.Contains(err.Error(), "[superset] project") {
		t.Errorf("two of a name: %v", err)
	}
	if id, err := (&Launcher{Run: projects(two).run}).projectID(ctx, "tidy"); err != nil || id != "t1" {
		t.Errorf("by skein's name: %s %v", id, err)
	}
	if id, err := (&Launcher{Run: projects(two).run, Project: "tidy"}).projectID(ctx, "acme"); err != nil || id != "t1" {
		t.Errorf("by [superset] project's name: %s %v", id, err)
	}
	r := projects(two)
	uuid := "0f1e2d3c-4b5a-4968-8776-655443322110"
	if id, err := (&Launcher{Run: r.run, Project: uuid}).projectID(ctx, "acme"); err != nil || id != uuid || len(r.ran) != 0 {
		t.Errorf("an id: %s %v %v", id, err, r.ran)
	}
	none := projects(`[]`)
	_, err := (&Launcher{Run: none.run, Records: t.TempDir()}).Start(ctx, "acme", "hub", cmd)
	if err == nil || !strings.Contains(err.Error(), "superset projects create --local --name acme") {
		t.Errorf("none: %v", err)
	}
	if strings.Contains(strings.Join(none.ran, "\n"), "create") {
		t.Errorf("something was made: %v", none.ran)
	}
}

// The line a terminal runs: exec, so the terminal ends with the session;
// skein's own PATH and folders, so the hooks write where skein
// reads, and each of them skein has unset unset, so the person's shell's
// values never leak in; and CLAUDE_CONFIG_DIR unset unless the
// start names one, since the person's shell may export its own.
//
// What it costs when this fails: a session in Superset finds another
// claude, writes its binding where skein never looks, or runs in the wrong
// account's home.
func TestSupersetsLineCarriesSkeinsEnvironment(t *testing.T) {
	s := &Launcher{Env: func(k string) string {
		return map[string]string{"PATH": "/a b/bin", moved: "/d", "OTHER": "/h"}[k]
	}}
	got, err := s.line(t.Context(), spec.Command{Argv: []string{"claude", "--name", "hub"}, Env: map[string]string{"SKEIN_AGENT": "hub"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "exec env " + envWords(t, map[string]string{"PATH": "/a b/bin", "SKEIN_AGENT": "hub", moved: "/d"}, "CLAUDE_CONFIG_DIR", "PARADEV_PANE_ID", "PARADEV_TAB_ID", "PARADEV_TERMINAL_ID", "SUPERSET_PANE_ID", "SUPERSET_TAB_ID", "SUPERSET_TERMINAL_ID") + " sh -c 'umask g-w,o-w; exec \"$@\"' sh claude --name hub"
	if got != want {
		t.Errorf("line:\n%s\nwant:\n%s", got, want)
	}
	home, _ := s.line(t.Context(), spec.Command{Argv: []string{"claude"}, Env: map[string]string{"CLAUDE_CONFIG_DIR": "/box/c"}}, "/s/agent.sh")
	if strings.Contains(home, "-u CLAUDE_CONFIG_DIR") || !strings.Contains(home, "CLAUDE_CONFIG_DIR=/box/c") {
		t.Errorf("a pinned home: %s", home)
	}
	if !strings.HasSuffix(home, " sh /s/agent.sh claude") || strings.Contains(home, "SUPERSET_") {
		t.Errorf("through the agent's script, which needs the terminal's names: %s", home)
	}
}

// A create that fails after Superset made the workspace (a timeout
// on a loaded machine) records what it made, so the next start runs in it
// and a stop archives it, never a second workspace beside an orphan.
//
// What it costs when this fails: every slow create leaves a tagged
// workspace nothing owns, which nothing ever archives.
func TestAFailedCreateKeepsTheWorkspaceItMade(t *testing.T) {
	ctx := context.Background()
	lists := 0
	r := &recorder{answer: map[string]func() ([]byte, error){
		"superset workspaces list": func() ([]byte, error) {
			lists++
			if lists == 1 {
				return []byte(`[{"id":"other","name":"acme-hub","type":"local","tags":"skein:acme"}]`), nil
			}
			return []byte(`[{"id":"other","name":"acme-hub","type":"local","tags":"skein:acme"},{"id":"w9","name":"acme-hub","type":"local","tags":"skein:acme"}]`), nil
		},
		"superset workspaces create": func() ([]byte, error) { return nil, errors.New("did not answer in 60s") },
	}}
	s := &Launcher{Run: r.run, Project: "0f1e2d3c-4b5a-4968-8776-655443322110", Records: t.TempDir()}
	_, err := s.Start(ctx, "acme", "hub", cmd)
	if err == nil || !strings.Contains(err.Error(), "made workspace w9 all the same") {
		t.Fatalf("%v", err)
	}
	if rec, err := s.readRecord("acme", "hub"); err != nil || rec.Workspace != "w9" {
		t.Errorf("record %+v %v", rec, err)
	}
}

// A second agent whose session would run in the folder another
// agent's live session runs in is refused, naming that agent, before
// Superset makes anything or skein records anything; the second in a folder
// of its own goes ahead, and so does the first agent's own restart. One
// folder by two names, through a link, is one folder, and a live session
// recorded before its folder was refuses any start, naming it.
//
// What it costs when this fails: two agents work in one tree, each
// overwriting the other's files, and nobody is told.
func TestSupersetRefusesASecondAgentInOneFolder(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	// in is cmd in the folder d, written as this system writes a path, which
	// is how a refusal names it.
	in := func(d string) spec.Command { c := cmd; c.Dir = filepath.FromSlash(d); return c }
	hub, err := s.Start(ctx, "acme", "hub", in("/r/acme"))
	if err != nil {
		t.Fatal(err)
	}
	made := strings.Count(calledSuperset(t, dir), "create")
	_, err = s.Start(ctx, "acme", "builder-2", in("/r/acme/"))
	if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub runs in "+filepath.FromSlash("/r/acme")+", so builder-2 was not started there") {
		t.Fatalf("a second agent in hub's folder: %v", err)
	}
	if n := strings.Count(calledSuperset(t, dir), "create"); n != made {
		t.Errorf("a refused start made %d things", n-made)
	}
	if _, err := os.Stat(filepath.Join(s.Records, "acme", "superset", "builder-2.json")); !os.IsNotExist(err) {
		t.Errorf("a refused start left a record: %v", err)
	}
	if _, err := s.Start(ctx, "acme", "builder-2", in("/h/agents/builder-2")); err != nil {
		t.Errorf("builder-2 in its own folder: %v", err)
	}
	if err := s.Close(ctx, hub, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "hub", in("/r/acme")); err != nil {
		t.Errorf("hub's own restart: %v", err)
	}

	// one folder by two names, as /var and /private/var on macOS
	folder := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "reviewer", in(folder)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "e2e", in(link)); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "reviewer runs in") {
		t.Errorf("a second agent in reviewer's folder through a link: %v", err)
	}

	// a folder that can't be resolved is neither reviewer's nor another
	loops := t.TempDir()
	for _, l := range [][2]string{{"loop2", "loop1"}, {"loop1", "loop2"}} {
		if err := os.Symlink(filepath.Join(loops, l[0]), filepath.Join(loops, l[1])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Start(ctx, "acme", "e2e", in(filepath.Join(loops, "loop1", "x"))); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "can't be told") {
		t.Errorf("a start in a folder that can't be resolved, beside a live agent: %v", err)
	}

	// a live session recorded before its folder was is refused by name
	rec := filepath.Join(s.Records, "acme", "superset", "reviewer.json")
	b, err := os.ReadFile(rec) //nolint:gosec // the test's own record
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]any
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "dir")
	if b, err = json.Marshal(old); err != nil || os.WriteFile(rec, b, 0o600) != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "lead", in(t.TempDir())); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "reviewer started before its folder was recorded") {
		t.Errorf("a session from before the folder was recorded: %v", err)
	}
}

// anOldHub starts hub in a folder, then makes its record the kind v0.1.2
// wrote, with no folder, and gives its workspace the type and the
// path Superset's list would print, when they are not "". It returns the
// record's bytes, to see nothing is written into it.
func anOldHub(t *testing.T, s *Launcher, fake, wsType, wsPath string) []byte {
	t.Helper()
	c := cmd
	c.Dir = t.TempDir()
	if _, err := s.Start(context.Background(), "acme", "hub", c); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(s.Records, "acme", "superset", "hub.json")
	b, err := os.ReadFile(rec) //nolint:gosec // the test's own record
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]any
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "dir")
	if b, err = json.Marshal(old); err != nil || os.WriteFile(rec, b, 0o600) != nil {
		t.Fatal(err)
	}
	ws, _ := old["workspace"].(string)
	for file, v := range map[string]string{"type": wsType, "path": wsPath} {
		if v == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(fake, "ws", ws, file), []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// A live agent from before v0.1.3 has no folder in its record, and
// the guard refused every start in the project, whatever the folder. The
// roster says where a start of it would run, and a worktree workspace's
// path is the fallback; a local workspace's path is the project's checkout,
// where its terminal is not, so it says nothing. Nothing found is written
// into the record.
//
// What it costs when this fails: no agent of the project starts while one
// old session lives, the orchestrator among them, or an agent starts in a
// folder another runs in.
func TestAnOldRecordWithNoFolderIsLookedUpInTheRosterThenItsWorktree(t *testing.T) {
	ctx := context.Background()
	in := func(d string) spec.Command { c := cmd; c.Dir = d; return c }
	roster := func(m map[string]string) func(string) string { return func(a string) string { return m[a] } }
	checkout := "/r/acme" // what a local workspace's path is

	// start is a start of builder-2 in folder beside an old hub, with the
	// roster's and the workspace's say, and the record as the start left it.
	start := func(t *testing.T, folder string, rosterOf map[string]string, wsType, wsPath string) error {
		t.Helper()
		fake := fakeSuperset(t)
		s := &Launcher{Run: Exec, Records: t.TempDir(), Folder: roster(rosterOf)}
		before := anOldHub(t, s, fake, wsType, wsPath)
		_, err := s.Start(ctx, "acme", "builder-2", in(folder))
		after, rerr := os.ReadFile(filepath.Join(s.Records, "acme", "superset", "hub.json")) //nolint:gosec // the test's own record
		if rerr != nil || string(after) != string(before) {
			t.Errorf("hub's record was written: %q, then %q (%v)", before, after, rerr)
		}
		return err
	}

	t.Run("a local workspace in the start's folder, with the roster's folder elsewhere, lets the start go ahead", func(t *testing.T) {
		folder := t.TempDir()
		if err := start(t, folder, map[string]string{"hub": "/h/agents/hub"}, "local", folder); err != nil {
			t.Errorf("a start beside an old session the roster puts elsewhere: %v", err)
		}
	})

	t.Run("the roster's folder being the start's folder refuses it, naming the agent", func(t *testing.T) {
		folder := t.TempDir()
		err := start(t, folder, map[string]string{"hub": folder}, "local", checkout)
		if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub runs in "+folder+", so builder-2 was not started there") {
			t.Errorf("a start in the roster's folder of an old session: %v", err)
		}
	})

	t.Run("a worktree workspace the roster doesn't name falls back to its path", func(t *testing.T) {
		if err := start(t, t.TempDir(), nil, "worktree", "/h/worktrees/acme/hub"); err != nil {
			t.Errorf("a start beside an old worktree session elsewhere: %v", err)
		}
		folder := t.TempDir()
		err := start(t, folder, nil, "worktree", folder)
		if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub runs in "+folder+", so builder-2 was not started there") {
			t.Errorf("a start in an old worktree session's folder: %v", err)
		}
	})

	t.Run("a local workspace the roster doesn't name refuses it, saying why", func(t *testing.T) {
		err := start(t, t.TempDir(), nil, "local", checkout)
		if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub started before its folder was recorded") ||
			!strings.Contains(err.Error(), "the roster has no folder for it") || !strings.Contains(err.Error(), "its workspace is a local one") ||
			!strings.Contains(err.Error(), "its folder is recorded at its next start") {
			t.Errorf("a local workspace and no roster folder: %v", err)
		}
	})

	t.Run("a worktree workspace with no path, and a list that can't be read, refuse it, saying why", func(t *testing.T) {
		err := start(t, t.TempDir(), nil, "worktree", "")
		if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "its worktree workspace has no path") {
			t.Errorf("a worktree workspace with no path: %v", err)
		}
		fake := fakeSuperset(t)
		s := &Launcher{Run: Exec, Records: t.TempDir()}
		anOldHub(t, s, fake, "worktree", "/h/worktrees/acme/hub")
		t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", "workspaces list")
		_, err = s.Start(ctx, "acme", "builder-2", in(t.TempDir()))
		if !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "told to fail") {
			t.Errorf("a workspace list that can't be read: %v", err)
		}
	})

	t.Run("a resume goes through the same check", func(t *testing.T) {
		fake := fakeSuperset(t)
		folder := t.TempDir()
		s := &Launcher{Run: Exec, Records: t.TempDir(), Folder: roster(map[string]string{"hub": folder})}
		anOldHub(t, s, fake, "", "")
		resume := spec.Command{Argv: []string{"claude", "--resume", "0f1e2d3c-4b5a-4968-8776-655443322110"}, Dir: folder}
		if _, err := s.Start(ctx, "acme", "builder-2", resume); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub runs in") {
			t.Errorf("a resume into the roster's folder of an old session: %v", err)
		}
		resume.Dir = t.TempDir()
		if _, err := s.Start(ctx, "acme", "builder-2", resume); err != nil {
			t.Errorf("a resume into a folder of its own: %v", err)
		}
	})
}
