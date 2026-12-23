package launchertest_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/orca"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// startCmd is the start every launcher here is asked for.
func startCmd() spec.Command {
	return spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."},
		Dir: "/w/builder-2", Env: map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}}
}

// The launchers this build ships, registered as cmd/skein's wire does but
// in a registry of the test's own, run nothing with no Runner given: each
// refuses every command and says what it would have run.
func TestTheShippedLaunchersRunNothing(t *testing.T) {
	t.Parallel()
	wired := new(spec.Launchers)
	if err := errors.Join(tmux.Register(wired), superset.Register(wired), orca.Register(wired)); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Orca is asked of nothing skein has no record of making
	state := isolate.TempDir(t)
	marks := map[string]any{"project": "acme", "handle": "w1", "incarnationId": "i1", "pid": 4242, "pidStarted": "s1"}
	record, err := json.Marshal(marks)
	if err == nil {
		err = os.MkdirAll(filepath.Join(state, "acme", "orca"), 0o700)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(state, "acme", "orca", "b.json"), record, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tmux", "superset", "orca"} {
		f, err := wired.Factory(name)
		if err != nil {
			t.Fatal(err)
		}
		l := f(spec.LauncherOptions{SupersetProject: "p1", Records: state})
		h := spec.NewHandle(name, "b", "w1", map[string]string{"terminal": "t1"})
		if name == "orca" {
			h = spec.NewHandle(name, "b", "w1", marks)
		}
		calls := map[string]error{}
		_, calls["start"] = l.Start(ctx, "acme", "b", startCmd())
		calls["close"] = l.Close(ctx, h, time.Second)
		_, calls["list"] = l.List(ctx, "acme")
		hold, _, err := l.State(ctx, h)
		calls["state"] = err
		if hold.Is != spec.HoldUnread {
			t.Errorf("%s: state read %v from a command it did not run", name, hold.Is)
		}
		for call, err := range calls {
			var r *spec.Refusal
			if !errors.As(err, &r) || !errors.Is(err, spec.ErrNotRun) || len(r.Argv) == 0 || r.Argv[0] != name {
				t.Errorf("%s %s: %v, want a refusal of a %s command", name, call, err, name)
			}
		}
		if wired.Runner(name) == nil {
			t.Errorf("%s: no runner", name)
		}
	}
	if _, err := wired.Factory("screen"); err == nil {
		t.Error("a launcher that does not exist was found")
	}
}

// The contract: Send and Resume are refused exactly when a launcher's
// caps say it cannot, and every launcher refuses another's handle or an old
// version of its own.
func TestEachLauncherDoesWhatItsCapsSay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	quiet := func(context.Context, []string) ([]byte, error) { return nil, nil }
	ls := []spec.Launcher{&tmux.Launcher{Run: quiet}, &superset.Launcher{Run: quiet, Project: "p1"}, &orca.Launcher{Run: quiet}, fake.New()}
	for _, l := range ls {
		caps := l.Capabilities()
		h := spec.NewHandle(l.Name(), "builder-2", "acme_builder-2", map[string]string{"terminal": "t1"})
		if err := l.Send(ctx, h, "hello"); errors.Is(err, spec.ErrNotSupported) == caps.Send {
			t.Errorf("%s: send %v with Send %v", l.Name(), err, caps.Send)
		}
		if _, err := l.Resume(ctx, h, startCmd()); errors.Is(err, spec.ErrNotSupported) == caps.NativeResume {
			t.Errorf("%s: resume %v with NativeResume %v", l.Name(), err, caps.NativeResume)
		}
		if l.Name() == "fake" {
			continue
		}
		other := h
		other.Launcher = "elsewhere"
		old := h
		old.Version = 0
		for _, bad := range []spec.Handle{other, old} {
			if err := l.Close(ctx, bad, 0); err == nil || errors.Is(err, spec.ErrNotRun) {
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
