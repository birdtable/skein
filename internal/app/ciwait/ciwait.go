// Package ciwait waits for a repo's CI runs, asking the forge at a pace every
// fleet's shared quota can bear: one list for all the runs a turn, a turn
// every few minutes.
package ciwait

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every is how long a wait goes between two turns.
const Every = 3 * time.Minute

// green is the one conclusion that passes: a run that was skipped or
// cancelled ran nothing, so it proves nothing.
const green = "success"

// repoName and runID are a repo and a run's id as they are typed.
var (
	repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	runID    = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
)

// Forge is what a wait asks: a page of a repo's runs, and one run by its id.
type Forge interface {
	spec.RunLists
	Run(ctx context.Context, repo, id string) (spec.CIRun, error)
}

// An Ask is the runs waited for, by id, and for how long at most.
type Ask struct {
	Repo    string
	IDs     []string
	Timeout time.Duration
}

// Wrong is what is wrong with a as it was typed, "" for nothing.
func (a Ask) Wrong() string {
	if !repoName.MatchString(a.Repo) {
		return fmt.Sprintf("%q is not a repo like owner/name", a.Repo)
	}
	for _, id := range a.IDs {
		if !runID.MatchString(id) {
			return fmt.Sprintf("%q is not a CI run's id, the number at the end of its url", id)
		}
	}
	switch {
	case len(a.IDs) == 0:
		return "no run's id was given"
	case a.Timeout <= 0:
		return fmt.Sprintf("--timeout %s is no time to wait", a.Timeout)
	}
	return ""
}

// Deps are a wait's forge, its clock, and where its words go: Say what
// became of the runs, Note what holds the wait up.
type Deps struct {
	Forge Forge
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
	Say   func(string)
	Note  func(string)
}

// waiting is a wait under way: the runs not ended yet, each as it was last
// read, and those that ended other than green.
type waiting struct {
	d    Deps
	repo string
	left []string
	seen map[string]spec.CIRun
	red  []string
}

// Wait asks for a's runs until each has ended or a.Timeout is over, says each as
// it ends and then how they stand, and is the exit code: done for all green,
// failed for any that ended another way, busy where time was up first, and
// not ready where a run could not be read even once. A read that fails later
// is said and made again at the next turn, and while the forge's limit is
// used up the next turn is after its reset.
func Wait(ctx context.Context, d Deps, a Ask) int {
	w := &waiting{d: d, repo: a.Repo, seen: map[string]spec.CIRun{}}
	for _, id := range a.IDs {
		if !slices.Contains(w.left, id) {
			w.left = append(w.left, id)
		}
	}
	all, end, said := len(w.left), d.Now().Add(a.Timeout), ""
	for {
		next := Every
		if err := w.turn(ctx); err != nil && ctx.Err() == nil {
			if used, ok := errors.AsType[*forgelimit.UsedUp](err); ok {
				next = max(next, used.Until.Sub(d.Now()))
			} else if id := w.unread(); id != "" {
				d.Say(fmt.Sprintf("run %s of %s could not be read: %v", id, a.Repo, err))
				return ending.Code(ending.NotReady)
			}
			if err.Error() != said {
				said = err.Error()
				d.Note("not read this time, asked again: " + said)
			}
		}
		if len(w.left) == 0 {
			return w.ended(all)
		}
		room := end.Sub(d.Now())
		if room <= 0 {
			return w.over("time up", all)
		}
		if d.Sleep(ctx, min(next, room)) != nil {
			return w.over("stopped", all)
		}
	}
}

// turn reads the runs that are left in one list and takes out, saying so,
// those that ended. The first list is the repo's newest runs; from then on
// it is the runs made between the oldest and the newest left, which stays
// the same, and so costs the shared quota nothing, until one of them moves.
// A run on neither, an old one or one of very many, is asked for by its id.
func (w *waiting) turn(ctx context.Context) error {
	from, to := w.made()
	list, err := w.d.Forge.RunList(ctx, w.repo, from, to)
	if err != nil {
		return err
	}
	for _, id := range slices.Clone(w.left) {
		at := slices.IndexFunc(list, func(r spec.CIRun) bool { return r.ID == id })
		var r spec.CIRun
		if at >= 0 {
			r = list[at]
		} else if r, err = w.d.Forge.Run(ctx, w.repo, id); err != nil {
			return err
		}
		w.seen[id] = r
		if r.Done() {
			w.end(r)
		}
	}
	return nil
}

// made is when the oldest and the newest run left were made, zero for both
// while one was never read.
func (w *waiting) made() (from, to time.Time) {
	for _, id := range w.left {
		r, ok := w.seen[id]
		if !ok {
			return time.Time{}, time.Time{}
		}
		if from.IsZero() || r.Created.Before(from) {
			from = r.Created
		}
		if r.Created.After(to) {
			to = r.Created
		}
	}
	return from, to
}

// unread is the first run left that was never read, "" for none.
func (w *waiting) unread() string {
	for _, id := range w.left {
		if _, ok := w.seen[id]; !ok {
			return id
		}
	}
	return ""
}

// end takes r, which ended, out of those left and says how it ended.
func (w *waiting) end(r spec.CIRun) {
	w.left = slices.DeleteFunc(w.left, func(id string) bool { return id == r.ID })
	how := r.Conclusion
	if how == "" {
		how = "ended with no conclusion"
	}
	if how != green {
		w.red = append(w.red, r.ID)
	}
	w.d.Say(fmt.Sprintf("%s %s: %s at %s, %s", r.ID, r.Name, how, r.Ended.UTC().Format("15:04Z"), r.URL))
}

// ended says how all the runs ended.
func (w *waiting) ended(all int) int {
	if len(w.red) > 0 {
		w.d.Say(w.reds(all))
		return ending.Code(ending.Failed)
	}
	w.d.Say(fmt.Sprintf("green: %d of %d", all, all))
	return ending.Code(ending.Done)
}

// reds is the runs that ended other than green, of all.
func (w *waiting) reds(all int) string {
	return fmt.Sprintf("not green: %s (%d of %d)", strings.Join(w.red, ", "), len(w.red), all)
}

// over says why the wait ended first, which runs had not, and the line that
// goes on waiting: a red one among the others is still the verdict.
func (w *waiting) over(why string, all int) int {
	how := make([]string, 0, len(w.left))
	for _, id := range w.left {
		state := "not read"
		if r, ok := w.seen[id]; ok {
			state = strings.ReplaceAll(r.Status, "_", " ")
		}
		how = append(how, id+" "+state)
	}
	w.d.Say(fmt.Sprintf("%s: %s (%d of %d). To go on: %s %s %s %s", why, strings.Join(how, ", "), len(w.left), all,
		names.Tool, names.CIWait, w.repo, strings.Join(w.left, " ")))
	if len(w.red) > 0 {
		w.d.Say(w.reds(all))
		return ending.Code(ending.Failed)
	}
	return ending.Code(ending.Busy)
}
