package launcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/shell"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// Every launcher answers the launcher interface.
var _ Launcher = (*fakelauncher.Launcher)(nil)

// recorder is a Runner that keeps every command and answers with out, or
// with what answer says for a command that starts with its key.
type recorder struct {
	ran    []string
	out    []byte
	err    error
	answer map[string]func() ([]byte, error)
}

func (r *recorder) run(_ context.Context, argv []string) ([]byte, error) {
	line := argvLine(argv)
	r.ran = append(r.ran, line)
	for prefix, f := range r.answer {
		if strings.HasPrefix(line, prefix) {
			return f()
		}
	}
	return r.out, r.err
}

var cmd = spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."},
	Dir: "/w/builder-2", Env: map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}}

// The launchers this build ships run nothing: For with no Runner refuses
// every command and says what it would have run.
func TestTheShippedLaunchersRunNothing(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"tmux", "superset"} {
		l, err := For(name, Options{SupersetProject: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		h := handle(name, "b", "w1", map[string]string{"terminal": "t1"})
		calls := map[string]error{}
		_, calls["start"] = l.Start(ctx, "acme", "b", cmd)
		calls["close"] = l.Close(ctx, h, time.Second)
		_, calls["list"] = l.List(ctx, "acme")
		hold, _, err := l.State(ctx, h)
		calls["state"] = err
		if hold.Is != Unread {
			t.Errorf("%s: state read %v from a command it did not run", name, hold.Is)
		}
		for call, err := range calls {
			var r *Refusal
			if !errors.As(err, &r) || !errors.Is(err, ErrNotRun) || len(r.Argv) == 0 || r.Argv[0] != name {
				t.Errorf("%s %s: %v, want a refusal of a %s command", name, call, err, name)
			}
		}
	}
	if _, err := For("screen", Options{}); err == nil {
		t.Error("a launcher that does not exist was found")
	}
	if RunnerFor("tmux") == nil || RunnerFor("superset") == nil {
		t.Fatal("no runner")
	}
}

// The contract: Send and Resume are refused exactly when a launcher's
// caps say it cannot, and every launcher refuses another's handle or an old
// version of its own.
func TestEachLauncherDoesWhatItsCapsSay(t *testing.T) {
	ctx := context.Background()
	ls := []Launcher{&tmux.Launcher{Run: (&recorder{}).run}, &superset.Launcher{Run: (&recorder{}).run, Project: "p1"}, fakelauncher.New()}
	for _, l := range ls {
		caps := l.Capabilities()
		h := handle(l.Name(), "builder-2", "acme_builder-2", map[string]string{"terminal": "t1"})
		if err := l.Send(ctx, h, "hello"); errors.Is(err, ErrNotSupported) == caps.Send {
			t.Errorf("%s: send %v with Send %v", l.Name(), err, caps.Send)
		}
		if _, err := l.Resume(ctx, h, cmd); errors.Is(err, ErrNotSupported) == caps.NativeResume {
			t.Errorf("%s: resume %v with NativeResume %v", l.Name(), err, caps.NativeResume)
		}
		if l.Name() == "fake" {
			continue
		}
		other := h
		other.Launcher = "elsewhere"
		old := h
		old.Version = 0
		for _, bad := range []Handle{other, old} {
			if err := l.Close(ctx, bad, 0); err == nil || errors.Is(err, ErrNotRun) {
				t.Errorf("%s closed a handle it should refuse: %+v", l.Name(), bad)
			}
		}
	}
}

// The one quoter's line reads back, through the same package's split,
// to the argv it was given, and an argv with a newline gives no line.
//
// What it costs when this fails: a line a person pastes runs other words than
// skein meant, or a second command after the newline.
func TestTheOneQuotersLineReadsBackToItsArgv(t *testing.T) {
	t.Parallel()
	argv := []string{"tmux", "-c", "/w/a b", "it's", "", "#{session_name}", "--name=builder-2"}
	line, err := shell.Quote(shell.POSIX, argv)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := shell.Split(shell.POSIX, line); err != nil || !slices.Equal(back, argv) {
		t.Errorf("%s reads back as %q, %v", line, back, err)
	}
	if _, err := shell.Quote(shell.POSIX, []string{"claude", "--", "a\nrm -rf ~"}); err == nil {
		t.Error("an argv with a newline gave a line")
	}
}

// A folder is the agent's launcher's to make only where its Caps say so:
// through a Mux, the agent's launcher is asked, and one without
// Caps.Workspace answers ErrNotSupported, so skein adds a git worktree.
//
// What it costs when this fails: tmux is asked for a folder it can't make
// and the start fails, or Superset's agent gets a git worktree beside the
// workspace Superset makes.
func TestOnlyALauncherWithTheCapabilityMakesTheFolder(t *testing.T) {
	plain, maker := fakelauncher.New(), fakelauncher.New()
	plain.Label, maker.Label = "plain", "maker"
	maker.Caps.Workspace = true
	m := &lifecycle.Mux{Default: "plain", By: map[string]Launcher{"plain": plain, "maker": maker}, Pick: func(a string) string {
		if a == "builder-2" {
			return "maker"
		}
		return ""
	}}
	ctx := context.Background()
	if _, err := lifecycle.Provide(ctx, m, ws.Workspace{Agent: "builder-1", Dir: "/d1"}); !errors.Is(err, ErrNotSupported) {
		t.Errorf("a launcher without the capability: %v", err)
	}
	p, err := lifecycle.Provide(ctx, m, ws.Workspace{Agent: "builder-2", Dir: "/d2"})
	if err != nil || p.Dir != "/d2" || !p.Made {
		t.Errorf("the agent's launcher with it: %+v %v", p, err)
	}
	if len(plain.Calls) != 0 || strings.Join(maker.Calls, ",") != "provide builder-2" {
		t.Errorf("calls: plain %v, maker %v", plain.Calls, maker.Calls)
	}
	if _, err := lifecycle.Provide(ctx, &tmux.Launcher{Run: Refuse}, ws.Workspace{Agent: "hub"}); !errors.Is(err, ErrNotSupported) {
		t.Errorf("tmux: %v", err)
	}
}

// A handle that was never recorded is said as that, not as a blank
// "'s handle for  was given to superset".
func TestAnEmptyHandleIsSaidInWords(t *testing.T) {
	err := checkHandle("superset", Handle{})
	if err == nil || !strings.Contains(err.Error(), "no handle was recorded") || strings.Contains(err.Error(), "was given to") {
		t.Errorf("%v", err)
	}
	if err := checkHandle("superset", Handle{Launcher: "tmux", Agent: "builder", Key: "k", Version: HandleVersion}); err == nil || !strings.Contains(err.Error(), "builder") {
		t.Errorf("%v", err)
	}
}
