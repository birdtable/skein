package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A command reads no folders of its own: plan and status take the Dirs the
// run read once at its start, where the command tree hands them in, and
// read every agent with them; config show and diff take them the same way (#3455).
//
// What it costs when this fails: a command reads its environment again
// below its start, and two parts of one run can name different state
// folders.
func TestACommandReadsNoFoldersOfItsOwn(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs, the process's one reader
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	reads := 0
	ReadDirs = func() (paths.Dirs, error) {
		reads++
		return was()
	}
	d := envDirs(t)
	out, code := capture(t, func() int { return Plan(d, PlanOptions{File: "../../formation/testdata/acme.toml"}) })
	if reads != 0 {
		t.Errorf("plan, handed its folders, read them %d times more (exit %d):\n%s", reads, code, out)
	}
	if _, code := ReadStatus(t.Context(), d, "../../formation/testdata/acme.toml"); reads != 0 {
		t.Errorf("status, handed its folders, read them %d times more (exit %d)", reads, code)
	}
	file := "../../formation/testdata/acme.toml"
	if out, code := capture(t, func() int { return ConfigShow(d, ConfigOptions{File: file, Agent: "hub"}) }); reads != 0 {
		t.Errorf("config show, handed its folders, read them %d times more (exit %d):\n%s", reads, code, out)
	}
	if out, code := capture(t, func() int { return ConfigDiff(d, ConfigOptions{File: file, Agent: "hub"}) }); reads != 0 {
		t.Errorf("config diff, handed its folders, read them %d times more (exit %d):\n%s", reads, code, out)
	}
}

// Where skein's folders can't be read, the run's one read refuses as
// unread, naming them, in one read, and the command is never run (#3455).
//
// What it costs when this fails: a run with no home goes on and writes
// where nobody looks.
func TestUnreadFoldersRefuseTheRun(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs, the process's one reader
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	reads := 0
	ReadDirs = func() (paths.Dirs, error) {
		reads++
		return paths.Dirs{}, errors.New("no home folder")
	}
	out, code := capture(t, func() int { _, code := ReadFolders(); return code })
	if code != ending.Code(ending.Failed) || reads != 1 || !strings.Contains(out, "could not read skein's folders: no home folder") {
		t.Errorf("with the folders unread, the read exited %d after %d reads:\n%s", code, reads, out)
	}
}

// status reads the ledger under the folders its start read, not under the
// state folder the environment names: an agent the ledger there says was
// started and never closed reads stopped unexpectedly (#3455).
//
// What it costs when this fails: status, doctor and the view read the
// ledger of another state folder than the one the run began with, and an
// agent that crashed reads not started.
func TestStatusReadsTheLedgerUnderItsFolders(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs, the process's one reader
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	own := envDirs(t)
	own.State = t.TempDir()
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	ReadDirs = func() (paths.Dirs, error) { return own, nil }
	if err := ledger.Append(own, ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Started, Reason: "declared, not running"}); err != nil {
		t.Fatal(err)
	}
	r, code := ReadStatus(t.Context(), own, p.file)
	for _, a := range r.Agents {
		if a.Name == "hub" && a.State != string(contract.StoppedUnexpectedly) {
			t.Errorf("hub, started in the ledger under %s and never closed, reads %s (%s), exit %d", own.State, a.State, a.Why, code)
		}
	}
	if lines, _, err := ledger.Read(envDirs(t), ""); err != nil || len(lines) != 0 {
		t.Errorf("a ledger was written under the environment's state folder: %d lines (%v)", len(lines), err)
	}
}

// askedInbox is an inbox that holds nothing and records the state folder
// each read was asked under.
type askedInbox struct{ asked []string }

func (a *askedInbox) Post(state, _, _ string, _ spec.InboxNote) error {
	a.asked = append(a.asked, state)
	return nil
}

func (a *askedInbox) Pending(state, _, _ string) (int, error) {
	a.asked = append(a.asked, state)
	return 0, nil
}

func (a *askedInbox) Waiting(state, _, _ string) ([]spec.InboxNote, error) {
	a.asked = append(a.asked, state)
	return nil, nil
}

// Status reads each agent's held notes through the inbox under the folders
// it read at its start, never under the environment's (#3455).
//
// What it costs when this fails: status counts the notes of another state
// folder than the one the run began with, and names an agent with a note
// waiting as holding none.
func TestStatusAsksTheInboxUnderItsFolders(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs and the wired inbox, the process's one each
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	own := envDirs(t)
	own.State = t.TempDir()
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	ReadDirs = func() (paths.Dirs, error) { return own, nil }
	in := &askedInbox{}
	t.Cleanup(spec.RegisterInbox(in))
	if _, code := ReadStatus(t.Context(), own, p.file); code != 0 {
		t.Fatalf("status exits %d", code)
	}
	if len(in.asked) == 0 {
		t.Fatal("status never asked the inbox what is held")
	}
	for _, state := range in.asked {
		if state != own.State {
			t.Errorf("status asked the inbox under %q, want the folder it read, %q", state, own.State)
		}
	}
}

// Send posts its note to the agent's inbox under the folders it read at its
// start, never under the environment's (#3455).
//
// What it costs when this fails: a note goes to an inbox under another
// state folder than the one the agent's hook watches, and waits there
// unread.
func TestSendPostsUnderItsFolders(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs, the process's one reader
	p := newProject(t, dispatchRoster)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	dryRun(t, false)
	own := envDirs(t)
	own.State = t.TempDir()
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	ReadDirs = func() (paths.Dirs, error) { return own, nil }
	posts := &postsTo{Store: inbox.NewMemory()}
	inbox.Use(posts)
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != 0 {
		t.Fatalf("send exits %d:\n%s", code, out)
	}
	if !slices.Contains(posts.states, own.State) {
		t.Errorf("the note was not posted under the folders send read, %s: posted under %v", own.State, posts.states)
	}
	box, err := inbox.Path(envDirs(t), "acme", "builder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(box); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an inbox was written under the environment's state folder: %v", err)
	}
}

// A command hands its launchers the state folder it read at its start, where
// they keep their records, never the environment's (#3455).
//
// What it costs when this fails: a launcher keeps a workspace's record under
// another state folder than the run's, and the next run neither finds nor
// archives the workspace it made.
func TestTheLaunchersKeepTheirRecordsUnderTheCommandsFolders(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs and launcherFor, the process's one each
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	own := envDirs(t)
	own.State = t.TempDir()
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	ReadDirs = func() (paths.Dirs, error) { return own, nil }
	var records []string
	swap(t, &launcherFor, func(_ string, o spec.LauncherOptions) (spec.Launcher, error) {
		records = append(records, o.Records)
		return p.fake, nil
	})
	out, code := capture(t, func() int { return Plan(own, PlanOptions{File: p.file}) })
	if len(records) == 0 {
		t.Fatalf("plan built no launcher (exit %d):\n%s", code, out)
	}
	for _, r := range records {
		if r != own.State {
			t.Errorf("a launcher keeps its records under %q, want the folder the command read, %q", r, own.State)
		}
	}
}

// Status reads each agent's binding under the folders it read at its start,
// never under the environment's (#3455): a binding there that will not read
// is named as unread.
//
// What it costs when this fails: status matches an agent's session by a
// binding of another state folder than the one its hook wrote, and reads a
// running agent as down, or a stopped one as running.
func TestStatusReadsTheBindingsUnderItsFolders(t *testing.T) { //nolint:paralleltest // serial: it swaps ReadDirs, the process's one reader
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	own := envDirs(t)
	own.State = t.TempDir()
	was := ReadDirs
	t.Cleanup(func() { ReadDirs = was })
	ReadDirs = func() (paths.Dirs, error) { return own, nil }
	path, err := paths.BindingIn(own.State, "acme", "hub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, code := ReadStatus(t.Context(), own, p.file)
	for _, a := range r.Agents {
		if a.Name == "hub" && !strings.Contains(a.Why+a.Note, "binding") {
			t.Errorf("hub's binding under %s does not read, and status reads hub as %s (%s; %s), exit %d", own.State, a.State, a.Why, a.Note, code)
		}
	}
}

// postsTo is a Store that records the state folder of each note posted to
// it, as its start may take the note before the test reads it.
type postsTo struct {
	inbox.Store
	states []string
}

func (p *postsTo) Post(d paths.Dirs, project, agent string, n inbox.Note) error {
	p.states = append(p.states, d.State)
	return p.Store.Post(d, project, agent, n)
}
