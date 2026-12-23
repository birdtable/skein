package claudebg

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubbed is why each of the suite's rows is skipped for this launcher.
const stubbed = "the claude launcher is a stub: its Runner refuses every start, so it hosts no session for this row to read"

// contractCommand is a Claude command line the suite's start hands over.
func contractCommand() spec.Command {
	return spec.Command{Argv: []string{Name, "--session-id", sid, "--name=acme_builder-2", "--model", "opus", "--", "Pick up ticket 41."}}
}

// claude is held to the Launcher contract as the launcher that runs
// nothing: given the refusing Runner of this build, every row that needs a
// hosted session is skipped, saying why, and what it does instead is
// checked: a start and a resume come back as the Runner's refusal with no
// handle, so nothing ran; close, list and state wait for the launcher to
// run; Send is a declared absence; Open names nothing; and Outside is
// unread, never an empty list.
//
// What it costs when this fails: a stub that starts a program, or one that
// says a session exists that nothing hosts, passes for a launcher that runs.
func TestContract(t *testing.T) {
	t.Parallel()
	skip := map[string]string{}
	for _, row := range []string{"start", "open", "close", "send", "list", "outside", "restart"} {
		skip[row] = stubbed
	}
	launchertest.Run(t, func(*testing.T) launchertest.Case {
		return launchertest.Case{Launcher: &Launcher{Run: spec.Refuse}, Command: contractCommand(), Skip: skip}
	})
	t.Run("runs nothing", func(t *testing.T) {
		t.Parallel()
		l := &Launcher{Run: spec.Refuse}
		ctx := t.Context()
		var refused *spec.Refusal
		h, err := l.Start(ctx, launchertest.Project, launchertest.Agent, contractCommand())
		if !errors.As(err, &refused) || h.Key != "" || h.Launcher != "" {
			t.Errorf("a start: %+v, %v; want the Runner's refusal and no handle", h, err)
		}
		resume := contractCommand()
		resume.Argv = []string{Name, "--resume", sid}
		if h, err := l.Resume(ctx, spec.Handle{}, resume); !errors.As(err, &refused) || h.Key != "" {
			t.Errorf("a resume: %+v, %v; want the Runner's refusal and no handle", h, err)
		}
		held := spec.NewHandle(Name, launchertest.Agent, "a1b2c3", nil)
		if err := l.Close(ctx, held, 0); !errors.Is(err, spec.ErrNotBuilt) {
			t.Errorf("Close: %v, want ErrNotBuilt", err)
		}
		if hs, err := l.List(ctx, launchertest.Project); !errors.Is(err, spec.ErrNotBuilt) || hs != nil {
			t.Errorf("List: %+v, %v; want ErrNotBuilt and none", hs, err)
		}
		if hold, _, err := l.State(ctx, held); !errors.Is(err, spec.ErrNotBuilt) || hold.Is != spec.HoldUnread {
			t.Errorf("State: %+v, %v; want unread and ErrNotBuilt", hold, err)
		}
		if l.Capabilities().Send || !errors.Is(l.Send(ctx, held, "hello"), spec.ErrNotSupported) {
			t.Error("Send is not a declared absence")
		}
		if cmd, ok := l.Open(held); ok {
			t.Errorf("Open: %+v, want none", cmd)
		}
		if outs, err := l.Outside(ctx, launchertest.Project); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
			t.Errorf("Outside: %+v, %v; want unread and no list", outs, err)
		}
	})
}
