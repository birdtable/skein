package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui/tuitest"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// unreadable is the made-up machine with nothing live readable: Claude's session
// list fails, and so do the process table, every worktree's git and the
// listing of Claude's transcript folders, so each number a screen is handed
// for it is null.
func unreadable(t *testing.T) read.Config {
	t.Helper()
	cfg := readtest.Config(t)
	projects := filepath.Join(cfg.ClaudeDir, "projects")
	if err := os.Chmod(projects, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(projects, 0o700) }) // so the test's folder can go
	if _, err := os.ReadDir(projects); err == nil {
		t.Skip("this account lists a folder of mode 0, so no transcript listing is refused here") //nolint:forbidigo // tests.admission.5: root and Windows list it; there is nothing to refuse
	}
	cfg.Sessions = func(context.Context) claude.Listing {
		why := "claude agents --json: exit status 1"
		return claude.Listing{Unread: []string{why}, NoList: []string{why}}
	}
	cfg.Procs = func() (proc.Table, error) { return proc.Table{}, errors.New("ps: exit status 1") }
	cfg.Git = func(context.Context, string) (gitread.State, error) {
		return gitread.State{}, errors.New("git status: exit status 128")
	}
	cfg.Shown = func(context.Context, string) ([]spec.AgentShown, error) { return nil, nil } // no round read a context
	return cfg
}

// agentsScreen is the acme project's agents with their context and worktree
// numbers, each through a Cell, and under the table each reason the reader
// gave: the shape the home and board screens take, for the cell's golden.
type agentsScreen struct {
	snap          api.Snapshot
	err           error
	claude        string // Claude's folder, a temp folder, drawn as $CLAUDE
	width, height int
}

func newAgentsScreen(cfg read.Config) tuitest.Screen {
	r := read.New(cfg)
	defer r.Close()
	snap, err := r.Snapshot(context.Background(), "acme", time.Time{})
	return &agentsScreen{snap: snap, err: err, claude: cfg.ClaudeDir}
}

func (s *agentsScreen) Init() tea.Cmd { return nil }

func (s *agentsScreen) Update(msg tea.Msg) tea.Cmd {
	if m, ok := msg.(tea.WindowSizeMsg); ok {
		s.width, s.height = m.Width, m.Height
	}
	return nil
}

func (s *agentsScreen) View() string {
	if s.err != nil {
		return s.err.Error()
	}
	look := widgets.Look{Plain: true}
	cols := []widgets.Column{{Head: "agent", Min: 10}, {Head: "state", Min: 11}, {Head: "context", Min: 12}, {Head: "dirty", Min: 12}, {Head: "unpushed", Min: 12}}
	rows := make([][]string, 0, len(s.snap.Agents))
	for _, a := range s.snap.Agents {
		rows = append(rows, []string{a.Name, a.State, contextCell(s.snap.Unread, a).String(),
			dirtyCell(s.snap.Unread, a).String(), unpushedCell(s.snap.Unread, a).String()})
	}
	out := []string{widgets.Table(look, cols, rows, s.width), ""}
	for _, u := range s.snap.Unread {
		why := strings.ReplaceAll(u.Why, s.claude, "$CLAUDE")
		out = append(out, ansi.Truncate(u.What+": "+why, s.width, "…"))
	}
	return strings.Join(out, "\n")
}

// contextCell is the context an agent's session has used, unread for the session
// list's reason where its session was not read.
func contextCell(unread []api.Unread, a api.Agent) Cell {
	if a.Context == nil {
		return Count[int](nil, ReasonFrom(unread, api.FromList))
	}
	return Count(a.Context.Used, ReasonFrom(unread, api.FromList))
}

// dirtyCell is an agent's uncommitted files, unread for its worktree's reason.
func dirtyCell(unread []api.Unread, a api.Agent) Cell {
	why := Reason(unread, a.Name+"'s worktree")
	if a.Git == nil {
		return Count[int](nil, why)
	}
	return Count(a.Git.Dirty, why)
}

// unpushedCell is an agent's unpushed commits, unread for the reader's reason.
func unpushedCell(unread []api.Unread, a api.Agent) Cell {
	why := Reason(unread, a.Name+"'s unpushed commits")
	if why == "" {
		why = Reason(unread, a.Name+"'s worktree")
	}
	if a.Git == nil {
		return Count[int](nil, why)
	}
	return Count(a.Git.Unpushed, why)
}

// A cell with no value draws "unread" and its reason, a value as itself, and on
// the made-up machine with the session list unreadable each agent's context
// says the list was not readable, and the frame gives why.
//
// What it costs when this fails: a screen draws a count it could not read as 0,
// and a person takes an agent with unsaved work for a clean one (R5).
func TestUnreadCell(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	three := 3
	for _, c := range []struct {
		cell Cell
		want string
		read bool
	}{
		{Count[int](nil, "list not readable"), "unread: list not readable", false},
		{Count[int](nil, ""), "unread: not reported", false},
		{Count(&three, "ignored"), "3", true},
		{Unread("ps: exit status 1"), "unread: ps: exit status 1", false},
	} {
		if c.cell.String() != c.want || c.cell.Read() != c.read {
			t.Errorf("the cell draws %q (read %v), want %q (read %v)", c.cell, c.cell.Read(), c.want, c.read)
		}
	}
	if f := Count[int](nil, "x").Fact("dirty"); f.Tone == Count(&three, "").Fact("dirty").Tone {
		t.Errorf("an unread fact is drawn in the tone of a read one: %+v", f)
	}

	frame := tuitest.Draw(unreadable(t), newAgentsScreen, 80, 24).Frame
	for _, name := range []string{"hub", "builder-2"} {
		line := rowOf(frame, name)
		if !strings.Contains(line, "unread: list") {
			t.Errorf("%s's context does not say the session list's reason:\n%s", name, frame)
		}
	}
	if !strings.Contains(frame, "the session list: claude agents --json: exit status 1") {
		t.Errorf("the frame does not give the session list's reason:\n%s", frame)
	}
}

// bareZero is a 0 standing alone: a count drawn as zero.
var bareZero = regexp.MustCompile(`(^|[^0-9.:])0($|[^0-9.:%])`)

// Every screen's golden over the unreadable machine holds the word unread and no
// bare 0, and the agents screen is held to testdata/unread-80.golden (write it with
// go test ./internal/surfaces/tui -run TestNoZeroForUnread -update, and read the diff).
//
// What it costs when this fails: a screen defaults a number it could not read to
// 0, and a stalled or dirty agent reads as idle or clean (R5).
func TestNoZeroForUnread(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	cfg := unreadable(t)
	tuitest.Check(t, "unread", cfg, newAgentsScreen)
	frames := map[string]string{"the agents screen as drawn": tuitest.Draw(cfg, newAgentsScreen, 80, 24).Frame}
	goldens, err := filepath.Glob(filepath.Join("testdata", "unread-*.golden"))
	if err != nil || len(goldens) == 0 {
		t.Fatalf("no golden over the unreadable machine in testdata (%v)", err)
	}
	for _, g := range goldens {
		b, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		frames[g] = string(b)
	}
	for name, frame := range frames {
		if !strings.Contains(frame, "unread") {
			t.Errorf("%s never says unread", name)
		}
		for n, line := range strings.Split(frame, "\n") {
			if bareZero.MatchString(line) {
				t.Errorf("%s:%d draws a bare 0: %q", name, n+1, line)
			}
		}
	}
}

// rowOf is the frame's line that starts with name.
func rowOf(frame, name string) string {
	for l := range strings.SplitSeq(frame, "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == name {
			return l
		}
	}
	return ""
}
