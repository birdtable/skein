// Package claudebg is the claude launcher: claude --bg, whose supervisor
// hosts the session as tmux does.
// It is a launcher, so it sits with the launchers,
// and it reaches them only through kernel/spec's launcher types: it hosts
// only Claude's command line.
//
// It is a stub until the live checks of claude --bg pass: it builds the argv of a
// start, a resume and a close and hands it to its Runner, which in this
// build refuses everything. tmux stays the default.
package claudebg

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Name is the launcher's name in skein.toml.
const Name = "claude"

// Launcher is the claude launcher.
type Launcher struct {
	Run spec.Runner
	// Trust is the runtime's folder trust (spec.Truster), nil where the
	// runtime keeps none, and Home the label of the config home it is given
	// in. A start gives the folder its trust through them first, since a
	// background session has no pane where a person could answer the prompt.
	Trust spec.Truster
	Home  string
}

var _ spec.Launcher = (*Launcher)(nil)

// Register adds the claude launcher to r, the launchers a build knows.
func Register(r *seam.Registry[spec.LauncherFactory]) error {
	return r.Add(Name, func(o spec.LauncherOptions) spec.Launcher {
		return &Launcher{Run: o.Runner()}
	})
}

// Name is "claude".
func (*Launcher) Name() string { return Name }

// Capabilities are what claude --bg offers: it hosts only Claude's command line, owns its
// resume, cannot type, does not survive a reboot, and lists by the list.
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{NativeResume: true, Labels: true, NoAccount: true}
}

// ErrNotClaude is a command line that is not Claude's: this launcher hosts
// nothing else.
var ErrNotClaude = errors.New("the claude launcher hosts only claude")

// dropped are the flags --bg is not documented to take: a
// start carries none of them until a live check says which are taken.
var dropped = map[string]int{"--session-id": 1, "--autocompact": 1}

// Argv is c as a background start: claude --bg with the runtime's flags,
// less the ones --bg does not document, run in the config home c names.
// The prompt after -- is kept. The environment beyond CLAUDE_CONFIG_DIR
// does not reach a background session; it moves into the settings file's
// env, which this stub does not write.
func Argv(c spec.Command) ([]string, error) {
	if len(c.Argv) == 0 || c.Argv[0] != Name {
		return nil, ErrNotClaude
	}
	out := []string{Name, "--bg"}
	rest := c.Argv[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			out = append(out, rest[i:]...)
			break
		}
		if n, ok := dropped[a]; ok {
			i += n
			continue
		}
		out = append(out, a)
	}
	if dir, ok := c.Env["CLAUDE_CONFIG_DIR"]; ok && dir != "" {
		out = append([]string{"env", "CLAUDE_CONFIG_DIR=" + dir}, out...)
	}
	return out, nil
}

// Start gives the folder its trust, then hands the background start to the
// Runner, which in this build refuses it and says what would have run.
func (l *Launcher) Start(ctx context.Context, _, _ string, c spec.Command) (spec.Handle, error) {
	if err := l.trustFirst(ctx, c); err != nil {
		return spec.Handle{}, err
	}
	argv, err := Argv(c)
	if err != nil {
		return spec.Handle{}, err
	}
	if _, err := l.Run(ctx, argv); err != nil {
		return spec.Handle{}, err
	}
	// The short id claude prints is the handle's key; reading it waits for
	// the launcher to run.
	return spec.Handle{}, spec.ErrNotBuilt
}

// Resume is a start with the runtime's resume command line: claude
// --resume <id> --bg continues the session under its own id (v2.1.257).
func (l *Launcher) Resume(ctx context.Context, _ spec.Handle, c spec.Command) (spec.Handle, error) {
	if !slices.Contains(c.Argv, "--resume") {
		return spec.Handle{}, errors.New("a resume needs the runtime's --resume command line")
	}
	return l.Start(ctx, "", "", c)
}

// Close is spec.ErrNotBuilt, and never runs claude rm, which judges the
// stand-down itself.
func (*Launcher) Close(context.Context, spec.Handle, time.Duration) error {
	return spec.ErrNotBuilt
}

// Send is not this launcher's: it never types.
func (*Launcher) Send(context.Context, spec.Handle, string) error {
	return spec.ErrNotSupported
}

// List would read claude agents --json --all --cwd <home> and keep the bound
// sessions; it waits for the launcher to run.
func (*Launcher) List(context.Context, string) ([]spec.Handle, error) {
	return nil, spec.ErrNotBuilt
}

// State waits with List.
func (*Launcher) State(_ context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	return spec.Holding{Is: spec.HoldUnread}, h, spec.ErrNotBuilt
}
