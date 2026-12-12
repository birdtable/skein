// Package removal is what skein clear removes, and its removal: paths of an
// agent's own, in its scratch or among its worktree's untracked and ignored
// files, which the agent would otherwise remove with rm -rf and a glob or a
// variable, the removals the runtime holds for a person. Each path is
// checked as the shell handed it, after every expansion, so a variable that
// expanded empty or to / is refused here and never reaches a removal. One
// refused path refuses the whole call, and nothing is removed (R1: Plan
// reads and changes nothing; Apply removes what a plan said goes).
package removal

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The roots a path may be in, as a plan names them.
const (
	RootScratch  = "scratch"
	RootWorktree = "worktree"
)

// gitFolder is git's own folder in a worktree, a file in a linked one,
// which no path of the call may name.
const gitFolder = ".git"

// The words a refusal says what to do instead with.
const (
	insteadLead    = "ask your lead with skein send"
	insteadGitRm   = "use git rm for a tracked file"
	insteadInside  = "name a path inside it"
	insteadNoEmpty = "check the variable that made it"
)

// Deps are what a plan reads: the agent's two roots and the readings of a
// path, each handed in, so the plan touches no file itself.
type Deps struct {
	// Cwd is the folder a relative path is read from.
	Cwd string
	// Scratch and Worktree are the agent's roots as skein names them,
	// before their links are followed; "" for a root the agent has none of.
	Scratch, Worktree string
	// Real is p with every link followed; p must be there.
	Real func(p string) (string, error)
	// Kind is what p is, its last part's link not followed.
	Kind func(p string) (Kind, error)
	// Tracked is whether git tracks rel, or anything under it, in the
	// worktree dir: in its index, staged or committed.
	Tracked func(ctx context.Context, dir, rel string) (bool, error)
	// Weigh is the size p's files take on the disk, and how many there are.
	Weigh func(p string) (bytes int64, files int, err error)
}

// Kind is what a path is: not there, a link, or anything else.
type Kind int

// The kinds of a path.
const (
	Missing Kind = iota
	Link
	Present
)

// An Item is one path the call names, and what is done with it.
type Item struct {
	// Arg is the path as the call named it; Path is where it is, its
	// parent's links followed and its own not.
	Arg, Path string
	// Root is the root it is in, RootScratch or RootWorktree.
	Root string
	// Gone is a path that is not there: nothing to do.
	Gone  bool
	Bytes int64
	Files int
}

// A Refusal is a path the call may not remove: why, and what to do
// instead.
type Refusal struct {
	Arg, Why, Instead string
}

// Error is r as the agent reads it.
func (r Refusal) Error() string {
	return fmt.Sprintf("%s: %s: %s", quoted(r.Arg), r.Why, r.Instead)
}

// A Plan is what a call removes, or why it removes nothing.
type Plan struct {
	Items   []Item
	Refused []Refusal
}

// Removes is whether the plan removes anything: no path was refused, and
// one is there.
func (p Plan) Removes() bool {
	return len(p.Refused) == 0 && slices.ContainsFunc(p.Items, func(it Item) bool { return !it.Gone })
}

// ErrNoPath is a call that names no path.
var ErrNoPath = fmt.Errorf("name the paths to remove")

// PlanFor reads each of args and says what goes. A path that can't be read
// is refused, since it may not be the agent's (R5). An error is a call
// that names nothing, or roots that can't be read; a refusal is in the
// plan.
func PlanFor(ctx context.Context, d Deps, args []string) (Plan, error) {
	if len(args) == 0 {
		return Plan{}, ErrNoPath
	}
	roots, err := realRoots(d)
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	for _, arg := range args {
		it, r := one(ctx, d, roots, arg)
		if r != nil {
			p.Refused = append(p.Refused, *r)
			continue
		}
		p.Items = append(p.Items, it)
	}
	return p, nil
}

// root is one of the agent's roots, its links followed.
type root struct{ name, path string }

// realRoots are the agent's roots, the scratch first, since an older
// layout kept it inside the worktree. A root that is not there is left out:
// nothing is in it.
func realRoots(d Deps) ([]root, error) {
	var out []root
	for _, r := range []root{{RootScratch, d.Scratch}, {RootWorktree, d.Worktree}} {
		if r.path == "" {
			continue
		}
		k, err := d.Kind(r.path)
		if err != nil {
			return nil, fmt.Errorf("the agent's %s could not be read: %w", r.name, err)
		}
		if k == Missing {
			continue
		}
		resolved, err := d.Real(r.path)
		if err != nil {
			return nil, fmt.Errorf("the agent's %s could not be read: %w", r.name, err)
		}
		out = append(out, root{r.name, resolved})
	}
	return out, nil
}

// one is arg's item, or why it is refused.
func one(ctx context.Context, d Deps, roots []root, arg string) (Item, *Refusal) {
	refuse := func(why, instead string) (Item, *Refusal) {
		return Item{}, &Refusal{Arg: arg, Why: why, Instead: instead}
	}
	if strings.TrimSpace(arg) == "" {
		return refuse("an empty path, as an unset variable makes", insteadNoEmpty)
	}
	abs := arg
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(d.Cwd, abs)
	}
	abs = filepath.Clean(abs)
	base := filepath.Base(abs)
	if base == string(filepath.Separator) || base == "." || base == ".." {
		return refuse("not a path inside a folder", insteadInside)
	}
	parent, err := d.Real(filepath.Dir(abs))
	if err != nil {
		return refuse("its folder could not be read: "+err.Error(), insteadLead)
	}
	path := filepath.Join(parent, base)
	r, rel, ok := inside(roots, path)
	if !ok {
		if isRoot(roots, path) {
			return refuse("the agent's scratch or worktree itself, or a folder that holds one, which stays", insteadInside)
		}
		if filepath.Dir(abs) != parent {
			return refuse("its folder leads through a link to "+parent+", outside the agent's scratch and worktree", insteadLead)
		}
		return refuse("outside the agent's scratch and worktree", insteadLead)
	}
	k, err := d.Kind(path)
	if err != nil {
		return refuse("it could not be read: "+err.Error(), insteadLead)
	}
	it := Item{Arg: arg, Path: path, Root: r.name, Gone: k == Missing}
	if r.name == RootWorktree {
		if why, instead := worktreeRefusal(ctx, d, r.path, rel, it.Gone); why != "" {
			return refuse(why, instead)
		}
	}
	if it.Gone {
		return it, nil
	}
	if k == Link {
		it.Files = 1
		return it, nil
	}
	if it.Bytes, it.Files, err = d.Weigh(path); err != nil {
		return refuse("its size could not be read: "+err.Error(), insteadLead)
	}
	return it, nil
}

// inside is the root path is strictly inside, and path relative to it.
func inside(roots []root, path string) (root, string, bool) {
	for _, r := range roots {
		rel, err := filepath.Rel(r.path, path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return r, filepath.Clean(rel), true
	}
	return root{}, "", false
}

// isRoot is whether path is one of roots, or a folder that holds one.
func isRoot(roots []root, path string) bool {
	for _, r := range roots {
		if rel, err := filepath.Rel(path, r.path); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return true
		}
	}
	return false
}

// quoted is s as the agent typed it, quoted where it is empty or has a
// space.
func quoted(s string) string {
	if s == "" || strings.ContainsAny(s, " \t") {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// Apply removes each item of p that is there, following no link, and is
// what could not be removed. A plan that refused a path removes nothing.
func Apply(p Plan, remove func(path string) error) []error {
	if len(p.Refused) > 0 {
		return nil
	}
	var errs []error
	for _, it := range p.Items {
		if it.Gone {
			continue
		}
		if err := remove(it.Path); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// Caller is who called skein clear: the agent's project and name, and
// the caller a ledger line names.
type Caller struct{ Project, Agent, By string }

// RecordRefused keeps p's refusals for the agent's lead: a ledger line,
// and the guard.decision line the Engine's worker tells the lead from. The refusal
// stands whether or not they are kept, so each error is handed back for
// the caller to say.
func RecordRefused(ctx context.Context, d paths.Dirs, events spec.EngineEvents, c Caller, p Plan, at time.Time) []error {
	var errs []error
	if err := ledger.Append(d, ledger.Line{At: at, Project: c.Project, Agent: c.Agent, Action: ledger.ClearRefused, Reason: p.Why(), By: c.By}); err != nil { //nolint:contextcheck // ledger.Append bounds its own wait
		errs = append(errs, fmt.Errorf("the ledger's line: %w", err))
	}
	if err := event.Send(ctx, events, d, RefusedEvent(c.Project, c.Agent, p, at)); err != nil {
		errs = append(errs, fmt.Errorf("the lead's note: %w", err))
	}
	return errs
}

// RecordCleared is the ledger line of a removal: what went, and what
// could not be removed.
func RecordCleared(d paths.Dirs, c Caller, reason string, at time.Time) error {
	return ledger.Append(d, ledger.Line{At: at, Project: c.Project, Agent: c.Agent, Action: ledger.Cleared, Reason: reason, By: c.By})
}

// RefusedEvent is p's refusals as the guard.decision line the Engine's worker tells
// the agent's lead from.
func RefusedEvent(project, agent string, p Plan, at time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{TS: at, Project: project, Agent: agent, Kind: spec.SpoolGuardDecision, Src: event.SrcClear,
		Data: map[string]any{"guard": spec.GuardClearName, "decision": spec.DecisionDeny, "reason": p.Why()}}
}

// Why is each refusal of p, as the agent reads it, on one line.
func (p Plan) Why() string {
	why := make([]string, 0, len(p.Refused))
	for _, r := range p.Refused {
		why = append(why, r.Error())
	}
	return strings.Join(why, "; ")
}

// worktreeRefusal is why rel, a path of the worktree dir, may not go, and
// what to do instead: git's own folder, or a path git tracks. A path that
// is gone is not asked of git, and nor is a folder with no .git of its
// own, an instance's, which skein made and git tracks nothing in.
func worktreeRefusal(ctx context.Context, d Deps, dir, rel string, gone bool) (why, instead string) {
	if slices.Contains(strings.Split(rel, string(filepath.Separator)), gitFolder) {
		return "git's own folder", insteadLead
	}
	if gone {
		return "", ""
	}
	if k, err := d.Kind(filepath.Join(dir, gitFolder)); err == nil && k == Missing {
		return "", ""
	}
	tracked, err := d.Tracked(ctx, dir, rel)
	if err != nil {
		return "whether git tracks it could not be read: " + err.Error(), insteadLead
	}
	if tracked {
		return "git tracks it, or a file in it", insteadGitRm
	}
	return "", ""
}

// Wired is a plan's reads of the agent's files from cwd, its folders'
// links followed through the agents' folders store, and tracked, git's
// reading of a worktree.
func Wired(cwd string, tracked func(ctx context.Context, dir, rel string) (bool, error)) Deps {
	return Deps{Cwd: cwd, Real: agentdir.Real, Tracked: tracked,
		Kind: func(p string) (Kind, error) {
			there, link, err := agentdir.Look(p)
			switch {
			case err != nil || !there:
				return Missing, err
			case link:
				return Link, nil
			}
			return Present, nil
		},
		Weigh: func(p string) (int64, int, error) {
			s, err := agentdir.Size(p, weighMax)
			return s.Bytes, s.Entries, err
		}}
}

// weighMax is how many entries a path's weighing walks before it stops.
const weighMax = 200_000

// ApplyWired is Apply through the agents' folders store, which follows no
// link.
func ApplyWired(p Plan) []error { return Apply(p, agentdir.Remove) }
