// Package launcher is the one way skein hosts a session: tmux, Superset and
// the claude launcher, each behind one interface (R8). A launcher hosts a
// process and knows nothing of what runs in it: the command line is a
// runtime's (internal/runtime), and the launcher only runs it, lists it by
// its label, and closes it.
//
// tmux and Superset run in adapters of their own (adapters/launcher/tmux
// and superset), and only the fakes SKEIN_TMUX and SKEIN_SUPERSET name
// under go test. The claude launcher still only says what it would run:
// its Runner is Refuse.
package launcher

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The launcher's types are kernel/spec's, and these names alias them, so no
// importer changes when they move: a launcher here is a spec.Launcher, and
// its handle a spec.Handle.
type (
	// Caps is what a launcher can do. The planner asks before it promises.
	Caps = spec.LauncherCaps
	// A Handle is a launcher's own record of a session, opaque to everything
	// else.
	Handle = spec.Handle
	// Hold is whether the launcher still holds a session.
	Hold = spec.Hold
	// Holding is whether the launcher still holds a session, and how its
	// process ended where the launcher kept that.
	Holding = spec.Holding
	// Launcher is the launcher interface, spec's.
	Launcher = spec.Launcher
	// A Labelled is one session a launcher holds, with its project.
	Labelled = spec.Labelled
	// An AllLister lists every project's sessions at once.
	AllLister = spec.AllLister
	// A Retirer clears away what a settled agent leaves.
	Retirer = spec.Retirer
	// An Orphan is what a launcher made for an agent the roster no longer
	// declares.
	Orphan = spec.Orphan
	// An Orphaner names and clears its orphans.
	Orphaner = spec.Orphaner
	// A Move is an agent whose workspace is to change layout.
	Move = spec.Move
	// A Mover changes its agents' workspace layouts.
	Mover = spec.Mover
	// A LayoutUse is one layout a project's agents have, and its cost.
	LayoutUse = spec.LayoutUse
	// A LayoutReporter says which layout each agent is to have.
	LayoutReporter = spec.LayoutReporter
	// An UnseenRecord is a record a listing did not hold.
	UnseenRecord = spec.UnseenRecord
	// An Unseer says which of its records a listing did not hold.
	Unseer = spec.Unseer
	// Settled is the caller's proof a Retire needs.
	Settled = spec.Settled
	// A WorkspaceProvider makes the agent's folder itself.
	WorkspaceProvider = spec.WorkspaceProvider
	// A Runner runs one command and returns what it printed on stdout.
	Runner = spec.Runner
	// A Refusal is a command Refuse turned away: what would have run.
	Refusal = spec.Refusal
	// Options are what the launchers need beyond a Command.
	Options = spec.LauncherOptions
	// A Factory makes one launcher from the project's options.
	Factory = spec.LauncherFactory
)

// HandleVersion is the shape of Handle this build writes.
const HandleVersion = spec.HandleVersion

// The three answers of a Hold. Unread is never read as Gone.
const (
	Unread = spec.HoldUnread
	Gone   = spec.HoldGone
	Held   = spec.HoldHeld
)

// The launcher's errors are spec's, the same values, so errors.Is holds
// across the two names.
var (
	// ErrKept is an orphan archive refused: left for a person.
	ErrKept = spec.ErrKept
	// ErrNotSettled is a Retire refused for want of its proof.
	ErrNotSettled = spec.ErrNotSettled
	// ErrNotSupported is a call a launcher's Caps say it cannot make.
	ErrNotSupported = spec.ErrNotSupported
	// ErrNotBuilt is a call whose answer skein does not read.
	ErrNotBuilt = spec.ErrNotBuilt
	// ErrNotRun is a command a launcher did not run.
	ErrNotRun = spec.ErrNotRun
)

// Refuse is the Runner of this build: it runs nothing and says what would
// have run.
func Refuse(ctx context.Context, argv []string) ([]byte, error) { return spec.Refuse(ctx, argv) }

// Registry is the launchers a build knows, by the name skein.toml gives.
type Registry = seam.Registry[Factory]

// Builtins are the launchers the build registered (spec.Wired, which
// cmd/skein's wire() fills), as a registry a caller may add to: the
// claude launcher, adapters/launcher/claudebg, is added by the code that
// wires a command (docs/extending.md).
func Builtins() *Registry {
	r := new(Registry)
	for _, n := range spec.Wired.Names() {
		if f, err := spec.Wired.Factory(n); err == nil {
			r.MustAdd(n, f)
		}
	}
	return r
}

// For is the launcher skein.toml names, from the built-ins.
func For(name string, o Options) (Launcher, error) { return From(Builtins(), name, o) }

// From is the launcher called name in r.
func From(r *Registry, name string, o Options) (Launcher, error) {
	f, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("there is no launcher called %q", name)
	}
	return f(o), nil
}

// SessionName is the name a launcher gives an agent's session:
// <project>_<agent>. `_` is outside the names an agent or project may take,
// so acme's web-hub and acme-web's hub never share one, and unlike
// `.` it means nothing in a tmux target.
func SessionName(project, agent string) string { return spec.SessionName(project, agent) }

// handle is a version-1 handle: spec's, which every launcher shares.
func handle(launcher, agent, key string, state any) Handle {
	return spec.NewHandle(launcher, agent, key, state)
}

// checkHandle refuses a handle another launcher, or another version, wrote.
func checkHandle(name string, h Handle) error { return spec.CheckHandle(name, h) }
