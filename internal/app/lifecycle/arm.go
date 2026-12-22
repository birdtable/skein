package lifecycle

// A repo's hooks, armed in its main clone from origin's default branch, so
// a push from any of its worktrees runs the hooks the repo holds and no
// branch checked out changes them (operator, 30 Nov: not
// every repo runs node). The roster names the folder or the tool for a repo
// in [repos."owner/name"] hooks; without it skein looks for hooks/ or
// .githooks/ on origin's default branch. hatch arms and reads, through the
// build's spec.HookArmer, which the caller hands in; skein runs no package install and no hook
// manager, and a tool's value is only read and reported. A machine without
// hatch is said, never a refused start (R9).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// ArmOf is what arming repo's main clone needs, nil where setting arms
// nothing: none, or a tool, which is read and never run. A clone that is
// not there yet is armed once it is, its folder read then.
func ArmOf(ctx context.Context, r spec.HookReads, repo, main, setting string) (*workspace.Arm, error) {
	if setting == workspace.HooksNone || slices.Contains(workspace.HookTools(), setting) {
		return nil, nil
	}
	a := workspace.Arm{Repo: repo, Main: main, Setting: setting}
	if !r.Cloned(main) {
		return &a, nil
	}
	return DecideArm(ctx, r, a)
}

// DecideArm reads a's folder and ref from its clone: origin's default
// branch, and the setting's folder or the first of HooksDetected it
// holds; nil where it holds none.
func DecideArm(ctx context.Context, r spec.HookReads, a workspace.Arm) (*workspace.Arm, error) {
	name, _, err := r.Default(ctx, a.Main)
	if err != nil {
		return nil, fmt.Errorf("%s's default branch: %w", a.Repo, err)
	}
	if name == "" {
		return nil, fmt.Errorf("%s sets no default branch (origin/HEAD)", a.Main)
	}
	a.From, a.Folder = "refs/remotes/"+name, a.Setting
	if a.Folder == "" {
		if a.Folder, err = r.HooksOnRef(ctx, a.Main, a.From, workspace.HooksDetected()); err != nil {
			return nil, fmt.Errorf("%s's hooks on %s: %w", a.Repo, a.From, err)
		}
		if a.Folder == "" {
			return nil, nil
		}
	}
	return &a, nil
}

// ArmLine is the plan's words for a.
func ArmLine(a workspace.Arm) string {
	if a.Folder == "" {
		return fmt.Sprintf("%s's hooks into %s once it is cloned, from origin's default branch", a.Repo, a.Main)
	}
	return fmt.Sprintf("%s's hooks from %s on %s into %s", a.Repo, a.Folder, a.From, filepath.Join(a.Main, ".git", workspace.ArmedFolder))
}

// ArmStep is the arm a start in repo's clone needs, nil where it is armed
// or arms nothing, with a warning for the plan: hatch missing, or what
// could not be read. A build that wired no armer, a nil one, arms nothing.
func ArmStep(ctx context.Context, r spec.HookReads, armer spec.HookArmer, repo, main, setting string) (*workspace.Arm, string) {
	a, err := ArmOf(ctx, r, repo, main, setting)
	if err != nil {
		return nil, "hooks not armed: " + err.Error()
	}
	if a == nil || a.Folder == "" {
		return a, ""
	}
	if armer == nil {
		return nil, ""
	}
	armed, _, err := armer.Armed(ctx, main, a.Folder, a.From)
	switch {
	case errors.Is(err, spec.ErrNoArmer):
		return nil, fmt.Sprintf("%s's hooks are not armed, and %v: its pushes run none of %s; the start goes ahead (R9)", repo, err, a.Folder)
	case err != nil:
		return nil, fmt.Sprintf("%s's hooks could not be read: %v", repo, err)
	case armed:
		if ok, _, err := r.PointsArmed(ctx, main); err == nil && !ok {
			// hatch reads the armed folder's content, not where git looks: a repo's own
			// install can move core.hooksPath off it, and arming sets it back.
			return a, ""
		}
		return nil, ""
	}
	return a, ""
}

// ArmNow arms a's clone through armer, its folder read now where the plan
// was made before the clone was there; a nil armer is a build that arms none.
func ArmNow(ctx context.Context, r spec.HookReads, armer spec.HookArmer, a workspace.Arm) error {
	if a.Folder == "" {
		d, err := DecideArm(ctx, r, a)
		if err != nil || d == nil {
			return err
		}
		a = *d
	}
	if armer == nil {
		return errors.New("this build arms no hooks")
	}
	return armer.Arm(ctx, a.Main, a.Folder, a.From)
}

// Unarmed is, for doctor and check, each clone of clones whose agents'
// pushes do not run its repo's hooks as origin's default branch holds
// them, through hatch hook armed, naming the agents; a tool's setting is
// reported where none of its hooks is the folder git runs. A clone not
// there yet is nothing to read. Missing hatch is one line, and a nil armer,
// a build that wired none, reads nothing.
func Unarmed(ctx context.Context, r spec.HookReads, armer spec.HookArmer, clones func(func(agent, repo, main, hooks string) bool)) []string {
	if armer == nil {
		return nil
	}
	var red []string
	for _, c := range cloned(r, clones) {
		line, noArmer := unarmedLine(ctx, r, armer, c.repo, c.main, c.hooks)
		if noArmer {
			return append(red, fmt.Sprintf("%v, so no repo's hooks are armed or read: install hatch", spec.ErrNoArmer))
		}
		if line != "" {
			red = append(red, c.who+": "+line)
		}
	}
	return red
}

// PointsOff is, for status, each clone of clones whose repo arms its hooks
// and whose git runs hooks from another folder than the one hatch arms,
// naming its agents: read from the clone's config, never by running hatch.
// What could not be read is doctor's to say.
func PointsOff(ctx context.Context, r spec.HookReads, clones func(func(agent, repo, main, hooks string) bool)) []string {
	cs := cloned(r, clones)
	lines := make([]string, len(cs))
	var g errgroup.Group
	g.SetLimit(pointsOffAtOnce)
	for i, c := range cs {
		g.Go(step.Guard(ctx, func() error {
			lines[i] = pointsOff(ctx, r, c)
			return nil
		}))
	}
	if err := g.Wait(); err != nil { // only a panic, which has ended the step: no read returns one, each keeps its own failure as no line
		return nil
	}
	return slices.DeleteFunc(lines, func(l string) bool { return l == "" })
}

// pointsOffAtOnce is how many clones PointsOff reads at once: each read is a few
// git runs, so a roster of 35 clones read one after another took seconds.
const pointsOffAtOnce = 8

// pointsOff is c's line for PointsOff, "" where the clone is armed or not read.
func pointsOff(ctx context.Context, r spec.HookReads, c *armClone) string {
	if a, err := ArmOf(ctx, r, c.repo, c.main, c.hooks); err != nil || a == nil {
		return ""
	}
	if ok, where, err := r.PointsArmed(ctx, c.main); err == nil && !ok {
		return fmt.Sprintf("%s: %s's pushes run hooks from %s, not the armed folder; doctor reads why", c.who, c.repo, cmp.Or(where, "git's own folder"))
	}
	return ""
}

// armClone is a main clone and the agents that start in it.
type armClone struct{ repo, main, hooks, who string }

// cloned is each main clone of clones that is there, once, in the order
// first met, with its agents.
func cloned(r spec.HookReads, clones func(func(agent, repo, main, hooks string) bool)) []*armClone {
	var order []*armClone
	byMain := map[string]*armClone{}
	clones(func(agent, repo, main, hooks string) bool {
		switch c := byMain[main]; {
		case !r.Cloned(main):
		case c == nil:
			byMain[main] = &armClone{repo, main, hooks, agent}
			order = append(order, byMain[main])
		default:
			c.who += ", " + agent
		}
		return true
	})
	return order
}

// toolUnset is the report for a repo whose roster names a hook manager,
// "" where one of its hooks is in the folder git runs hooks from.
func toolUnset(ctx context.Context, r spec.HookReads, main, tool string) string {
	dir, managers, err := r.Managers(ctx, main)
	switch {
	case err != nil:
		return fmt.Sprintf("its %s hooks not read: %v", tool, err)
	case slices.Contains(managers, tool):
		return ""
	}
	return fmt.Sprintf("the roster names %s for its hooks, and no %s hook is in %s: run %s's own install there; skein never does", tool, tool, dir, tool)
}

// unarmedLine is a clone's red line, "" for armed; noArmer where hatch is
// not there to read it.
func unarmedLine(ctx context.Context, r spec.HookReads, armer spec.HookArmer, repo, main, hooks string) (line string, noArmer bool) {
	if slices.Contains(workspace.HookTools(), hooks) {
		return toolUnset(ctx, r, main, hooks), false
	}
	a, err := ArmOf(ctx, r, repo, main, hooks)
	if a == nil {
		return unreadLine("hooks not read: ", err), false
	}
	ok, why, err := armer.Armed(ctx, main, a.Folder, a.From)
	switch {
	case errors.Is(err, spec.ErrNoArmer):
		return "", true
	case err != nil:
		return unreadLine(repo+"'s hooks not read: ", err), false
	case ok:
		return "", false
	}
	return fmt.Sprintf("%s's pushes do not run %s from %s: %s", repo, a.Folder, a.From, strings.TrimSpace(cmp.Or(why, "not armed"))), false
}

// unreadLine is prefix and err's words, "" for no error.
func unreadLine(prefix string, err error) string {
	if err == nil {
		return ""
	}
	return prefix + err.Error()
}

// NoPrePush is, for doctor and check, each clone of clones whose repo's
// roster sets no hooks, whose default branch holds none of the folders skein
// arms, and whose clone has no hook manager's shim: its pushes run no
// pre-push at all, naming its agents. Whether a repo should be gated is its
// owner's rule, so these are said and never red. A clone that could not be
// read is Unarmed's to say.
func NoPrePush(ctx context.Context, r spec.HookReads, clones func(func(agent, repo, main, hooks string) bool)) []string {
	var out []string
	for _, c := range cloned(r, clones) {
		if a, err := ArmOf(ctx, r, c.repo, c.main, c.hooks); a != nil || err != nil || c.hooks != "" {
			continue
		}
		if line := noHookLine(ctx, r, c.repo, c.main); line != "" {
			out = append(out, c.who+": "+line)
		}
	}
	return out
}

// noHookLine is the report for one such clone, "" where a manager's shim is there.
func noHookLine(ctx context.Context, r spec.HookReads, repo, main string) string {
	_, managers, err := r.Managers(ctx, main)
	if err != nil || len(managers) > 0 {
		return ""
	}
	return fmt.Sprintf("%s's default branch holds none of %s and the roster sets no hooks: its pushes run no pre-push", repo, strings.Join(workspace.HooksDetected(), ", "))
}
