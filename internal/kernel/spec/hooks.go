package spec

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Hook finding kinds (#415).
const (
	// HookNeedsProgram: a manager's config is tracked, and the program its
	// shim execs is not on the PATH.
	HookNeedsProgram = "needs-program"
	// HookOrphanShim: a shim of a manager whose config the repo does not
	// track, which runs nothing.
	HookOrphanShim = "orphan-shim"
	// HookInterpreter: the program the hook's first line names is not on the PATH.
	HookInterpreter = "interpreter"
	// HookNoOp: a hook that does nothing but succeed.
	HookNoOp = "no-op"
	// HookUnreadable: a hook whose text could not be read, which is not assumed fine.
	HookUnreadable = "unreadable"
)

// A HookFinding is one thing wrong with a hook an agent would meet.
type HookFinding struct {
	Hook, Path, Kind string
	// Need is the program the finding is about, the manager for a shim.
	Need string
	// ExitsWithout is an orphan shim that exits 0 when its manager is missing.
	ExitsWithout bool
	Detail       string
}

// ErrNoFolder is an agent's folder that is not there yet: it has no hooks to
// read, which is not a finding.
var ErrNoFolder = errors.New("the folder is not there")

// A HookReader reads, and never runs, the hooks a git command in dir would
// run, and says what is wrong with them for a session whose PATH is path,
// or skein's own where path is "", which a session inherits then.
type HookReader interface {
	HookFindings(ctx context.Context, dir, path string) ([]HookFinding, error)
}

var (
	hooksMu sync.Mutex
	hooks   HookReader
)

// RegisterHooks wires r as the build's hook reader and returns a function
// that puts back what was wired before, for a test's cleanup.
func RegisterHooks(r HookReader) (restore func()) {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	prev := hooks
	hooks = r
	return func() {
		hooksMu.Lock()
		defer hooksMu.Unlock()
		hooks = prev
	}
}

// WiredHooks is the hook reader the build wired, or ErrNotRegistered naming it.
func WiredHooks() (HookReader, error) {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	if hooks == nil {
		return nil, fmt.Errorf("the hook reader: %w", ErrNotRegistered)
	}
	return hooks, nil
}

// ErrNoArmer is a machine with no program to arm a clone's hooks: the arm
// is not made and the clone runs none of them, which is said, never a
// refused start (R9).
var ErrNoArmer = errors.New("hatch, which arms a clone's hooks, is not on PATH")

// A HookArmer arms a clone's hooks from a ref, so no branch checked out in it
// changes what runs: folder is the hooks folder from the top
// of the tree, from the ref it is read from, dir the top of a clone or a
// worktree's work tree.
type HookArmer interface {
	// Armed is whether a push from dir runs folder's hooks as from holds
	// them; why says what is wrong when it does not.
	Armed(ctx context.Context, dir, folder, from string) (ok bool, why string, err error)
	// Arm installs from's folder into dir's git dir and points the clone's
	// core.hooksPath at it.
	Arm(ctx context.Context, dir, folder, from string) error
}

// HookReads is what deciding a clone's hooks reads of git.
type HookReads interface {
	// Cloned is whether main is there.
	Cloned(main string) bool
	// Default is origin's default branch as the clone names it,
	// origin/main, and the commit it is at; "" where it sets none.
	Default(ctx context.Context, main string) (name, at string, err error)
	// HooksOnRef is the first of folders ref holds as a folder, "" for none.
	HooksOnRef(ctx context.Context, main, ref string, folders []string) (string, error)
	// Managers is the folder git in dir runs hooks from and the managers
	// whose shims are in it.
	Managers(ctx context.Context, dir string) (string, []string, error)
	// PointsArmed is whether git in dir runs its hooks from the folder
	// hatch arms, read from its config; where is the folder it runs.
	PointsArmed(ctx context.Context, dir string) (ok bool, where string, err error)
}

// SetArmer wires a as the build's hook armer and returns a function that
// puts back what was wired before, for a test's cleanup.
func (l *Launchers) SetArmer(a HookArmer) (restore func()) { return wire(l, &l.armer, a) }

// SetHookReads wires r as what the build reads of git to decide a clone's
// hooks, and returns a function that puts back what was wired before.
func (l *Launchers) SetHookReads(r HookReads) (restore func()) { return wire(l, &l.hookReads, r) }

// wire sets *field, one of l's, to v under l's lock, and returns a function
// that puts back what it held.
func wire[T any](l *Launchers, field *T, v T) (restore func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := *field
	*field = v
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		*field = prev
	}
}

// Arming is the build's hook reads and its armer, each nil where it wired
// none: no reads arms and reads nothing, and no armer arms nothing.
func (l *Launchers) Arming() (HookReads, HookArmer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hookReads, l.armer
}
