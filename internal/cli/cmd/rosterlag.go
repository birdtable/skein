package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// rosterFetchAge is how often the watch fetches its roster's clone to read
// how it stands against its origin: once a minute, whatever its rounds, and
// no more often after a fetch that failed, so an offline watch does not
// wait out a fetch every round (#661's review).
const rosterFetchAge = time.Minute

// rosterBehind is the line saying the roster at file is in a clone behind
// its origin's default branch, so the commits pushed to it are not what
// skein runs, "" when it is current, and unread, what could not be
// read when a reading failed. A roster in no clone, or in one whose origin
// sets no default branch, has nothing to be behind, and says nothing; any
// other failure is unread, never "in step" (R5). Only a roster at the top
// of its working tree is in a roster clone: one further down is a file in
// a repo that holds more than the roster, such as a project's own or
// skein's testdata, and is not skein's to read so. fetch is the watch's,
// which fetches the clone first, at most once in rosterFetchAge; the
// commands that only read compare with the last fetch. It changes nothing,
// and blocks nothing: a start and check go on whatever it says (R9).
func rosterBehind(ctx context.Context, file string, fetch bool) (line, unread string) {
	clone, l, unread := rosterLag(ctx, file, fetch)
	if clone == "" || l.Behind == 0 {
		return "", unread
	}
	return behindLine(clone, l, ""), ""
}

// rosterLag is the roster at file's clone and its Lag, as rosterBehind
// reads them: clone "" for a roster that is in no roster clone or has
// nothing to be behind, and unread for a reading that failed.
func rosterLag(ctx context.Context, file string, fetch bool) (clone string, l gitread.Lag, unread string) {
	dir, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		return "", gitread.Lag{}, err.Error()
	}
	clone, err = gitread.Toplevel(ctx, dir)
	same, serr := lifecycle.SameFolder(clone, dir)
	switch {
	case errors.Is(err, gitread.ErrNotARepo):
		return "", gitread.Lag{}, ""
	case err != nil:
		return "", gitread.Lag{}, err.Error()
	case serr != nil:
		return "", l, fmt.Sprintf("whether %s is its clone %s can't be told: %v", dir, clone, serr) // l is still the zero Lag
	case !same:
		return "", gitread.Lag{}, ""
	}
	if fetch {
		_ = gitread.FetchUnlessTried(ctx, clone, rosterFetchAge, time.Now()) //nolint:errcheck // a failed fetch is said just below, from its record
	}
	// a clone whose last fetch failed knows an old origin: its lag is not
	// known until a fetch works again (#661's review: offline, the roster
	// read as in step)
	if ff, ok := gitread.ReadFetchFailure(clone); ok {
		why, _, _ := strings.Cut(ff.Err, "\n")
		return "", gitread.Lag{}, fmt.Sprintf("roster not fetched since %s: %s, so its lag is not known", ff.At.Local().Format("2006-01-02 15:04"), why)
	}
	l, err = gitread.LagOf(ctx, clone)
	switch {
	case errors.Is(err, gitread.ErrNoDefault):
		return "", gitread.Lag{}, ""
	case err != nil:
		return "", gitread.Lag{}, err.Error()
	}
	return clone, l, ""
}

// behindLine is the line naming l's lag and why it is not applied: a
// diverged clone as diverged, with anything else in the way; a clone
// behind with what is in the way, failed, what failed in the fast-forward,
// or, clean, that the watch fast-forwards it and the line that applies it.
func behindLine(clone string, l gitread.Lag, failed string) string {
	if failed != "" {
		failed = "the fast-forward failed: " + failed
	}
	return lagLine(clone, l, failed)
}

// refusedLine is behindLine for a fast-forward skein would not try, why it
// would not: nothing failed, since nothing ran.
func refusedLine(clone string, l gitread.Lag, why string) string { return lagLine(clone, l, why) }

// lagLine is behindLine's words, with why in place of the clean clone's.
func lagLine(clone string, l gitread.Lag, why0 string) string {
	if l.Diverged() {
		line := fmt.Sprintf("roster has diverged from origin/%s (%d ahead, %d behind), not applied", l.Default, l.Ahead, l.Behind)
		if obs := l.Obstacles(); len(obs) > 0 {
			line += ": " + strings.Join(obs, ", and ")
		}
		return line + " (" + newest(l.Commits) + ")"
	}
	why := l.Why()
	switch {
	case why != "":
	case why0 != "":
		why = why0
	default:
		why = fmt.Sprintf("its checkout is clean, and the watch fast-forwards it at its next round, or git -C %s merge --ff-only origin/%s applies them now", clone, l.Default)
	}
	return fmt.Sprintf("roster is %s behind origin/%s, not applied: %s (%s)", plural(l.Behind, "commit", "commits"), l.Default, why, newest(l.Commits))
}

// newest is commits, newest first: the first three, and how many more.
func newest(commits []string) string {
	if len(commits) > 3 {
		commits = append(commits[:3:3], fmt.Sprintf("%d more", len(commits)-3))
	}
	return strings.Join(commits, "; ")
}

// rosterUnread is how a failed reading of the roster's lag is said, in
// status's and doctor's unread lists and the fleet worker's log; a fetch that
// failed says so itself.
func rosterUnread(why string) string {
	if strings.HasPrefix(why, "roster not fetched since ") {
		return why
	}
	return "roster lag not read: " + why
}

// rosterCurrent is the watch's step on f's roster clone, after its fetch
// (#657): a clean clone behind its
// origin's default branch is fast-forwarded through GitWrite, the roster's
// own clone and nothing else, and what it applied is logged to the ledger;
// the round's reread then runs on the new roster. A diverged or dirty
// clone, one that is also the main clone of a repo f's agents work in
// (never a project clone), or one whose fast-forward fails, is left as it
// is and named, as rosterBehind names it. It returns the line saying what
// was applied, "" for none, and rosterBehind's two.
func rosterCurrent(ctx context.Context, d paths.Dirs, f *formation.Formation, by string) (applied, line, unread string) {
	clone, l, unread := rosterLag(ctx, f.Path(), true)
	switch {
	case clone == "" || l.Behind == 0:
		return "", "", unread
	case !l.FastForward():
		return "", behindLine(clone, l, ""), ""
	case agentsClone(d, f, clone):
		return "", refusedLine(clone, l, "it is also the main clone of a repo the roster's agents work in, or holds an agent's folder, which skein does not move"), ""
	case GitWrite == nil:
		return "", refusedLine(clone, l, "no git writer is wired"), ""
	}
	// a checkout runs the filters and drivers the clone's own config names,
	// as the watch's user: refused, as a fetch refuses its programs (#237;
	// #663's proof ran a filter.<name>.smudge)
	if err := gitread.RefuseCheckoutConfig(ctx, clone); err != nil {
		return "", refusedLine(clone, l, "skein does not fast-forward it: "+err.Error()), ""
	}
	gitDir, err := gitread.GitDir(ctx, clone)
	if err != nil {
		return "", behindLine(clone, l, "its git folder could not be read: "+err.Error()), ""
	}
	// read again just before the merge: still on its branch, clean, and an
	// ancestor of origin's, as it was read above (#663's review)
	if now, err := gitread.LagOf(ctx, clone); err != nil || !now.FastForward() || now.Behind != l.Behind {
		return "", refusedLine(clone, l, "it changed while it was read, and is read again at the next round"), ""
	}
	if err := GitWrite.FastForward(ctx, clone, l.Default, filepath.Join(gitDir, "index.lock")); err != nil {
		why := err.Error()
		if errors.Is(err, workspace.ErrLocked) {
			why += ", the roster is fast-forwarded at a later round"
		}
		return "", behindLine(clone, l, why), ""
	}
	applied = fmt.Sprintf("fast-forwarded the roster's clone %s to origin/%s: %s applied (%s)", clone, l.Default, plural(l.Behind, "commit", "commits"), newest(l.Commits))
	_ = ledger.Append(d, ledger.Line{Project: f.Project, Action: ledger.FastForwarded, Reason: applied, By: by}) //nolint:errcheck,contextcheck // a lost line is lost; the fleet worker's log has it; ledger.Append is the surface's baselined call; the line takes ctx when it goes through the application (7.7 rule 7)
	return applied, "", ""
}

// agentsClone is whether clone is the main clone of a repo one of f's
// agents works in, whose worktrees hang off it, or holds an agent's own
// folder (a dir = pointing into it, #663's review).
func agentsClone(folders paths.Dirs, f *formation.Formation, clone string) bool {
	for _, a := range f.Agents {
		if d, err := f.CloneDir(folders, a.Repo); a.Repo != "" && err == nil && lifecycle.MaybeSame(d, clone) { // one that can't be told is not moved: an agent's clone is never the roster's to move
			return true
		}
		if d, err := f.AgentDir(folders, a); err == nil && lifecycle.MaybeWithin(clone, d) {
			return true
		}
	}
	return false
}
