package contract

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeLauncher is the fake as a launcher that runs: its Calls are what
// reached its runner, and with resume set it resumes natively.
func fakeLauncher(resume bool) func(*testing.T) LauncherCase {
	return func(*testing.T) LauncherCase {
		f := fake.New()
		f.Caps.NativeResume = resume
		return LauncherCase{
			Launcher: f, Project: "acme", Agent: "builder-2", Runs: true,
			Command: spec.Command{Argv: []string{"claude", "--resume", "s1"}},
			Reached: func() int {
				n := 0
				for _, c := range f.Calls {
					if verb, _, _ := strings.Cut(c, " "); verb == "start" || verb == "resume" || verb == "close" || verb == "enter" {
						n++
					}
				}
				return n
			},
			PlantOutside: func() spec.Handle { return f.AddOutside("acme", "acme-notes", "notes") },
		}
	}
}

// The suite every launcher is held to, run against the fake, with and
// without native resume.
//
// What it costs when this fails: a launcher hands back a handle with no
// key, which no later call can find; closes a session that has not stood
// down; or reads what skein did not start as nothing, and a stop closes it.
func TestLauncher(t *testing.T) {
	t.Run("fake", func(t *testing.T) { Launcher(t, fakeLauncher(false)) })
	t.Run("fake, resuming natively", func(t *testing.T) { Launcher(t, fakeLauncher(true)) })
}

// idle is a launcher that runs nothing, as a stub that only says what it
// would run does (claude --bg's): it hands back a handle and reaches
// no runner, and what skein did not start is unread.
type idle struct{}

func (idle) Name() string                                            { return "idle" }
func (idle) Capabilities() spec.LauncherCaps                         { return spec.LauncherCaps{} }
func (idle) Open(spec.Handle) (spec.Command, bool)                   { return spec.Command{}, false }
func (idle) List(context.Context, string) ([]spec.Handle, error)     { return nil, spec.ErrNotBuilt }
func (idle) Close(context.Context, spec.Handle, time.Duration) error { return nil }
func (idle) Send(context.Context, spec.Handle, string) error         { return spec.ErrNotSupported }
func (idle) Start(_ context.Context, project, agent string, _ spec.Command) (spec.Handle, error) {
	return spec.NewHandle("idle", agent, spec.SessionName(project, agent), nil), nil
}
func (idle) Resume(context.Context, spec.Handle, spec.Command) (spec.Handle, error) {
	return spec.Handle{}, spec.ErrNotSupported
}
func (idle) State(_ context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	return spec.Holding{Is: spec.HoldUnread}, h, spec.ErrNotBuilt
}
func (idle) Outside(context.Context, string) ([]spec.Outside, error) {
	return nil, spec.OutsideUnread("idle")
}
func (l idle) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	return spec.CloseSettledOf(ctx, l, h, grace, s)
}

// The variant that runs nothing, held by a launcher that runs nothing.
func TestALauncherThatRunsNothingKeepsItsVariant(t *testing.T) {
	Launcher(t, func(*testing.T) LauncherCase {
		return LauncherCase{Launcher: idle{}, Project: "acme", Agent: "builder-2", Reached: func() int { return 0 }}
	})
}
