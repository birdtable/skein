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
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// rosterFetchAge is how often the watch fetches its roster's clone to read
// how it stands against its origin: once in five minutes, whatever its
// rounds, and no more often after a fetch that failed, so an offline watch
// does not wait out a fetch every round (#661's review). It was a minute,
// which fetched on every safety round of an idle fleet, four git processes
// each time; what it buys is the line saying the roster is behind, and a
// push to the roster is applied within five minutes all the same.
const rosterFetchAge = 5 * time.Minute

// rosterBehind is the line saying the roster at file, f's, is in a clone
// behind its origin's default branch, so the commits pushed to it are not
// what skein runs, "" when it is current, and unread, what could not be
// read when a reading failed. A roster in no clone, or in one whose origin
// sets no default branch, has nothing to be behind, and says nothing; any
// other failure is unread, never "in step" (R5). Which clone is a roster's
// is rosterLag's. A clone the round could fast-forward is named with
// the round's own refusal where it has one (ffRefusal), so status never
// says the round moves a clone it refuses. f is nil for a roster
// that does not load, read as rosterLag reads one. fetch is the watch's,
// which fetches the clone first, at most once in rosterFetchAge; the
// commands that only read compare with the last fetch. It changes nothing,
// and blocks nothing: a start and check go on whatever it says (R9).
func rosterBehind(ctx context.Context, d paths.Dirs, f *roster.Formation, file string, fetch bool) (line, unread string) {
	clone, l, unread := rosterLag(ctx, d, f, file, fetch)
	if clone == "" || l.Behind == 0 {
		return "", unread
	}
	return behindOrRefused(ctx, d, f, clone, l), ""
}

// StatedRoster is status's reading of its roster's lag, which a test whose
// rows must not differ by what git answers in time hands in.
var StatedRoster = rosterStated //nolint:gochecknoglobals // the seam on git, set only by a test

// rosterStated is rosterBehind's line for status, which also names a change
// of the clone's own once the clone is in step: a fast-forward leaves one
// where it is, and what skein runs then differs from what was pushed. check
// and doctor do not say it, since a person runs them on the roster they are
// writing.
func rosterStated(ctx context.Context, d paths.Dirs, f *roster.Formation) (line, unread string) {
	clone, l, unread := rosterLag(ctx, d, f, f.Path(), false)
	switch {
	case clone == "":
		return "", unread
	case l.Behind > 0:
		return behindOrRefused(ctx, d, f, clone, l), ""
	case len(l.Dirty) > 0:
		return fmt.Sprintf("roster differs from origin/%s here: %s", l.Default, l.Edits()), ""
	}
	return "", ""
}

// behindOrRefused is the line for the clone behind at l: the round's own refusal of
// one it could fast-forward, else behindLine's.
func behindOrRefused(ctx context.Context, d paths.Dirs, f *roster.Formation, clone string, l gitread.Lag) string {
	if f != nil && l.FastForward() {
		if why := ffRefusal(ctx, d, f, clone); why != "" {
			return refusedLine(clone, l, why)
		}
	}
	return behindLine(clone, l, "")
}

// rosterLag is the roster at file's clone and its Lag, as rosterBehind
// reads them: clone "" for a roster that is in no roster clone or has
// nothing to be behind, and unread for a reading that failed. A roster at
// the top of its working tree is in a roster clone, and so is one further
// down when f names that clone's repo as where its phase or run logs are
// (ownsClone): several projects' rosters share one clone, each in a
// folder of its own. Any other roster further down is a file in a
// repo that holds more than the roster, such as a project's own or
// skein's testdata, and is not skein's to read so.
func rosterLag(ctx context.Context, d paths.Dirs, f *roster.Formation, file string, fetch bool) (clone string, l gitread.Lag, unread string) {
	dir, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		return "", gitread.Lag{}, err.Error()
	}
	clone, err = gitread.KeptToplevel(ctx, dir)
	same, serr := lifecycle.SameFolder(clone, dir)
	switch {
	case errors.Is(err, gitread.ErrNotARepo):
		return "", gitread.Lag{}, ""
	case err != nil:
		return "", gitread.Lag{}, err.Error()
	case serr != nil:
		return "", l, fmt.Sprintf("whether %s is its clone %s can't be told: %v", dir, clone, serr) // l is still the zero Lag
	case !same && (f == nil || !ownsClone(d, f, clone)):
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
	l, err = gitread.KeptLag(ctx, clone)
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
// or, with nothing in the way, that the watch fast-forwards it and the line
// that applies it.
func behindLine(clone string, l gitread.Lag, failed string) string {
	if failed != "" {
		failed = "the fast-forward failed: " + failed
	}
	return lagLine(clone, l, failed)
}

// refusedLine is behindLine for a fast-forward skein would not try, why it
// would not: nothing failed, since nothing ran.
func refusedLine(clone string, l gitread.Lag, why string) string { return lagLine(clone, l, why) }

// lagLine is behindLine's words, with why0 in place of those for a clone with
// nothing in the way.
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
		state := "its checkout is clean"
		if edits := l.Edits(); edits != "" {
			state = edits + ", which the incoming commits do not touch"
		}
		why = fmt.Sprintf("%s, and the fleet's next round fast-forwards it, or git -C %s merge --ff-only --no-overwrite-ignore origin/%s applies them now", state, clone, l.Default)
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

// A rosterStep is the round's step on its roster clone: Applied, the line
// saying what it applied, Line, rosterBehind's line for a clone left
// behind, and Unread, a reading that failed. For a clone left behind, Why
// is what kept it, without the counts and commits each round changes, so
// rounds with one cause read alike (a changed tracked path is named in
// it), InWay the paths of the clone's own the merge waits on,
// and Clone and Default the clone and origin's default branch.
type rosterStep struct {
	Applied, Line, Unread string
	Clone, Default, Why   string
	InWay                 []string
}

// rosterStepOf is the watch's step on f's roster clone, after its fetch
// (#657): a clone behind its origin's default branch, with nothing of its
// own where the incoming commits write (gitread.Lag.InWay), is
// fast-forwarded through GitWrite, the roster's own clone and nothing
// else, and what it applied is logged to runs.jsonl; the round's reread
// then runs on the new roster. A change the commits do not touch stays as it
// is. A diverged clone, one with something in the way, one ffRefusal
// refuses, or one whose fast-forward fails, is left as it is and named, as
// rosterBehind names it.
func rosterStepOf(ctx context.Context, d paths.Dirs, f *roster.Formation, by string) rosterStep {
	clone, l, unread := rosterLag(ctx, d, f, f.Path(), true)
	if clone == "" || l.Behind == 0 {
		return rosterStep{Unread: unread}
	}
	s := rosterStep{Clone: clone, Default: l.Default, InWay: l.InWay()}
	left := func(line, why string) rosterStep {
		s.Line, s.Why = line, why
		return s
	}
	if !l.FastForward() {
		return left(behindLine(clone, l, ""), l.Why())
	}
	if why := ffRefusal(ctx, d, f, clone); why != "" {
		return left(refusedLine(clone, l, why), why)
	}
	if GitWrite == nil {
		return left(refusedLine(clone, l, "no git writer is wired"), "no git writer is wired")
	}
	gitDir, err := gitread.GitDir(ctx, clone)
	if err != nil {
		why := "its git folder could not be read: " + err.Error()
		return left(behindLine(clone, l, why), "the fast-forward failed: "+why)
	}
	// read again just before the merge: still on its branch, nothing in the
	// way, and an ancestor of origin's, as it was read above (#663's review)
	now, err := gitread.LagOf(ctx, clone)
	if err == nil && now.Behind == l.Behind && !now.FastForward() {
		s.InWay = now.InWay()
		return left(behindLine(clone, now, ""), now.Why()) // l was kept from before a person's change, which moves no git file
	}
	if err != nil || !now.FastForward() || now.Behind != l.Behind {
		const why = "it changed while it was read, and is read again at the next round"
		return left(refusedLine(clone, l, why), why)
	}
	applied := fmt.Sprintf("fast-forwarded the roster's clone %s to origin/%s: %s applied (%s)", clone, l.Default, plural(l.Behind, "commit", "commits"), newest(l.Commits))
	if err := step.Act(ctx, func(ctx context.Context) error { // the merge and its line are one act: neither is left without the other
		if err := GitWrite.FastForward(ctx, clone, l.Default, filepath.Join(gitDir, "index.lock")); err != nil {
			return err
		}
		_ = ledger.AppendDone(ctx, d, ledger.Line{Project: f.Project, Action: ledger.FastForwarded, Reason: applied, By: by}) //nolint:errcheck // a lost line is lost; the fleet worker's log has it
		return nil
	}); err != nil {
		why := err.Error()
		if errors.Is(err, workspace.ErrLocked) {
			why += ", the roster is fast-forwarded at a later round"
		}
		s.InWay = namedInTheWay(why)
		first, _, _ := strings.Cut(why, "\n")
		return left(behindLine(clone, l, why), "the fast-forward failed: "+strings.TrimSuffix(first, ":"))
	}
	s.Applied = applied
	return s
}

// ffRefusal is why the round does not fast-forward f's roster clone, behind
// and with nothing in the way: one an agent works in (agentsClone), or one whose own config
// names a program a checkout runs, which would run as the watch's user and
// is refused as a fetch refuses its programs (#237; #663's proof ran a
// filter.<name>.smudge). "" when the round moves it. The round and every
// reader of the lag ask it, so they say the same.
func ffRefusal(ctx context.Context, d paths.Dirs, f *roster.Formation, clone string) string {
	if agentsClone(d, f, clone) {
		return "it is also the main clone of a repo the roster's agents work in, or holds an agent's folder, which skein does not move"
	}
	if err := gitread.RefuseCheckoutConfig(ctx, clone); err != nil {
		return "skein does not fast-forward it: " + err.Error()
	}
	return ""
}

// ownsClone is whether f names clone's repo as where its phase or its run
// logs are: the roster's own clone, then, wherever in it the roster sits.
// A clone that can't be resolved is not f's.
func ownsClone(folders paths.Dirs, f *roster.Formation, clone string) bool {
	repos := make([]string, 0, 2)
	if f.Phase != nil {
		repos = append(repos, f.Phase.Repo)
	}
	for _, r := range f.RunLogs() {
		repos = append(repos, r.Repo)
	}
	for _, repo := range repos {
		if d, err := f.CloneDir(folders, repo); err == nil {
			if same, err := lifecycle.SameFolder(d, clone); err == nil && same {
				return true
			}
		}
	}
	return false
}

// agentsClone is whether clone is the main clone of a repo one of f's
// agents works in, whose worktrees hang off it, or holds an agent's own
// folder (a dir = pointing into it, #663's review). The roster's own clone
// (ownsClone) is not refused for the agents' worktrees off it, which a
// fast-forward of its checkout never touches: several projects share it,
// and some of their agents work in its repo. An agent's folder in
// it still is.
func agentsClone(folders paths.Dirs, f *roster.Formation, clone string) bool {
	own := ownsClone(folders, f, clone)
	for _, a := range f.Agents {
		if d, err := f.CloneDir(folders, a.Repo); !own && a.Repo != "" && err == nil && lifecycle.MaybeSame(d, clone) { // one that can't be told is not moved: an agent's clone is never the roster's to move
			return true
		}
		if d, err := f.AgentDir(folders, a); err == nil && lifecycle.MaybeWithin(clone, d) {
			return true
		}
	}
	return false
}
