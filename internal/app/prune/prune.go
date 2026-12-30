// Package prune is what of skein's agents' folders may go, and their going:
// a roster agent's scratch and tmp untouched for a while, and the whole
// folder of an agent no roster names, an orphan. Nothing goes that holds a
// change no commit has or a commit no remote holds, nor a live agent's
// folder (R3), nor anything whose state could not be read (R5); each item
// kept says why. Plan reads and changes nothing; Apply deletes what a plan
// said goes (R1).
package prune

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Options say what a plan reads.
type Options struct {
	// Agents is the project's agents folder in skein's state:
	// <state>/<project>/agents.
	Agents string
	// Named is whether the roster names an agent, or an instance of one of
	// its kinds; a folder it doesn't name is an orphan.
	Named func(agent string) bool
	// Only, when set, is the one folder planned: an orphan's when Gone,
	// as remove plans it once the roster no longer names the agent, else
	// as Named says, as a stop plans its agent's scratch.
	Only string
	Gone bool
	// Live is whether an agent's session runs, or why that could not be
	// read.
	Live func(ctx context.Context, agent string) (bool, string)
	// Git reads a repository's status in what would go.
	Git spec.Git
	// After is how long scratch must be untouched before it goes.
	After time.Duration
	Now   time.Time
	// Weigh is a folder's weight, kept or walked (Weights.Weigh); nil walks
	// every folder fresh, and reads the disk that what goes takes.
	Weigh Weigher
}

// A Weigher is path's weight, and whether it is a kept one, not a fresh walk;
// fresh asks for a walk whatever is kept. A walk ends with ctx.
type Weigher func(ctx context.Context, path string, fresh bool) (w agentdir.Weight, kept bool, err error)

// An Item is one thing a plan weighed: a roster agent's scratch or tmp entry, or
// an agent's whole folder.
type Item struct {
	Agent string
	Path  string
	// Orphan is a folder no roster names (or remove's).
	Orphan bool
	// Bytes are the disk its files take or, where About, the sum of their
	// lengths as its walk read them; Touched is when it was last written, zero
	// where it was not weighed.
	Bytes   int64
	About   bool
	Touched time.Time
	Delete  bool
	Why     string
	// Held is how many of its repositories keep it for commits no remote
	// holds.
	Held int
	// repos are the repositories in it; kept is whether its weight is a
	// kept one (Weights), not a fresh walk.
	repos []string
	kept  bool
}

// Plan is every item of o.Agents and whether it goes, and why. A missing
// agents folder is nothing to prune; one that can't be listed is an error, and
// so is a plan that ctx ended: it weighs no further item, and answers beside
// ctx's error the items it had judged, so a caller may still act on those.
func Plan(ctx context.Context, o Options) ([]Item, error) {
	ents, err := agentdir.List(o.Agents)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, e := range ents {
		name := e.Name
		if !e.Dir || (o.Only != "" && name != o.Only) {
			continue
		}
		out = append(out, agent(ctx, o, name)...)
		if err := ctx.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// held are the folders of a roster agent that are pruned by age: its
// scratch and its TMPDIR.
func held() []string { return []string{"scratch", "tmp"} }

// agent is the items of one agent's folder. A live agent's is one item and
// weighed not at all: nothing of it goes, and skein writes in it while the
// agent runs, so a kept weight of it would never do. Whether the agent runs is
// read before the walk, which it spares, and again before anything goes, since
// an agent may have started while its folders were walked. Where ctx ends, the
// items are those judged before.
func agent(ctx context.Context, o Options, name string) []Item {
	dir := filepath.Join(o.Agents, name)
	orphan := (o.Gone && o.Only == name) || (!o.Gone && (o.Named == nil || !o.Named(name)))
	var items []Item
	if orphan {
		items = []Item{{Agent: name, Path: dir, Orphan: true}}
	} else {
		for _, sub := range held() {
			at := filepath.Join(dir, sub)
			ents, err := agentdir.List(at)
			if err != nil {
				return []Item{{Agent: name, Path: at, Why: unreadStays + err.Error()}}
			}
			for _, e := range ents {
				items = append(items, Item{Agent: name, Path: filepath.Join(at, e.Name)})
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	whole := Item{Agent: name, Path: dir, Orphan: orphan}
	if whole.Why = o.inUse(ctx, name); whole.Why != "" {
		return []Item{whole}
	}
	for i := range items {
		if ctx.Err() != nil {
			items = items[:i]
			break
		}
		items[i] = o.judge(ctx, items[i])
	}
	if slices.ContainsFunc(items, func(it Item) bool { return it.Delete }) {
		// a walk that took all of ctx's time still has what it judged read again
		again, end := context.WithTimeout(context.WithoutCancel(ctx), lastLook)
		defer end()
		if whole.Why = o.inUse(again, name); whole.Why != "" {
			return []Item{whole}
		}
	}
	return items
}

// lastLook is how long the read before a delete, whether the agent runs, may
// take.
const lastLook = 10 * time.Second

// inUse is why name's folder stays whatever is in it: it runs, or that could
// not be read; "" where it does not run.
func (o Options) inUse(ctx context.Context, name string) string {
	live, why := o.live(ctx, name)
	switch {
	case why != "":
		return fmt.Sprintf("could not tell whether %s runs, so its folder stays (R5): %s", name, why)
	case live:
		return name + " runs now, and a live agent's folder is its own (R3)"
	}
	return ""
}

// judge is it weighed and decided, and sized where it goes. A kept weight may
// be older than the folder's newest file: what goes is decided again on a
// fresh walk. The disk it takes is a second and much slower walk that nothing
// ends part way, so only a plan by hand makes it: the Engine's, which has a
// limit, says what its own walk added up.
func (o Options) judge(ctx context.Context, it Item) Item {
	got := o.decide(ctx, o.weigh(ctx, it, false))
	if got.Delete && got.kept {
		got = o.decide(ctx, o.weigh(ctx, it, true))
	}
	if !got.Delete || o.Weigh != nil {
		return got
	}
	sz, err := agentdir.Size(got.Path, math.MaxInt)
	if err != nil {
		got.Delete, got.Why = false, unreadStays+err.Error()
	}
	got.Bytes, got.About = sz.Bytes, false
	return got
}

// unreadStays begins why an item that could not be read stays.
const unreadStays = "could not be read, so it stays: "

func (o Options) live(ctx context.Context, name string) (bool, string) {
	if o.Live == nil {
		return false, "no reader of what runs"
	}
	return o.Live(ctx, name)
}

// decide is whether it goes: an orphan whatever its age, scratch once
// untouched for After, and neither while a repository in it holds work, nor
// one that already says why it stays: a folder that could not be walked (R5).
func (o Options) decide(ctx context.Context, it Item) Item {
	if it.Why != "" {
		return it
	}
	if !it.Orphan {
		if age := o.Now.Sub(it.Touched); age < o.After {
			it.Why = fmt.Sprintf("touched %s ago, under the %s scratch is kept", span(age), span(o.After))
			return it
		}
	}
	why, held := o.unsaved(ctx, it)
	if it.Held = held; why != "" {
		it.Why = why
		return it
	}
	it.Delete = true
	it.Why = "untouched for " + span(o.Now.Sub(it.Touched))
	if it.Orphan {
		it.Why = "no roster names " + it.Agent
	}
	return it
}

// A heldReader is a Git that remembers which repositories hold commits no
// remote has: HeldStatus answers for one of those as Status last did, until
// the repository moves, and is Status for any other. Its answer may keep a
// folder and never have it deleted.
type heldReader interface {
	HeldStatus(ctx context.Context, dir string) (spec.Worktree, error)
}

// unsaved is what of the repositories in it is not committed or not
// pushed, or could not be read, "" for nothing; held is how many of them
// hold commits no remote has.
func (o Options) unsaved(ctx context.Context, it Item) (string, int) {
	var why []string
	held := 0
	for _, r := range it.repos {
		name, _ := filepath.Rel(filepath.Dir(it.Path), r) //nolint:errcheck // r is under it.Path
		if o.Git == nil {
			why = append(why, name+" is a repository, and no git reader was handed in")
			continue
		}
		status := o.Git.Status
		if h, ok := o.Git.(heldReader); ok {
			status = h.HeldStatus
		}
		w, err := status(ctx, r)
		switch {
		case err != nil:
			why = append(why, fmt.Sprintf("%s's git status could not be read: %v", name, err))
		case w.Dirty != nil && *w.Dirty > 0:
			why = append(why, fmt.Sprintf("%s has %s not committed", name, english.Plural(*w.Dirty, "path", "paths")))
		case w.Unpushed != nil && *w.Unpushed > 0:
			held++
			why = append(why, fmt.Sprintf("%s has %s no remote holds", name, english.Plural(*w.Unpushed, "commit", "commits")))
		case w.Clean() != spec.Yes:
			why = append(why, fmt.Sprintf("%s's git status did not say what is unsaved: %s", name, w.Why))
		}
	}
	return strings.Join(why, "; "), held
}

// weigh is it with when its newest file was written and the repositories in
// it, through o.Weigh, else a fresh walk; an item that can't be walked says so
// and stays.
func (o Options) weigh(ctx context.Context, it Item, fresh bool) Item {
	weigh := o.Weigh
	if weigh == nil {
		weigh = Walk
	}
	w, kept, err := weigh(ctx, it.Path, fresh)
	if err != nil {
		it.Why = unreadStays + err.Error()
		return it
	}
	it.Bytes, it.About, it.Touched, it.repos, it.kept = w.Bytes, true, w.Touched, w.Repos, kept
	return it
}

// Walk is path's weight from a walk of it: the Weigher that keeps nothing.
func Walk(ctx context.Context, path string, _ bool) (agentdir.Weight, bool, error) {
	w, err := agentdir.Weigh(ctx, path)
	return w, false, err
}

// Apply deletes each item a plan said goes; what could not be deleted is
// in the errors, each naming its path.
func Apply(items []Item) []error {
	var errs []error
	for _, it := range items {
		if it.Delete {
			if err := agentdir.Remove(it.Path); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

// span is d as a person says it: days, hours or minutes.
func span(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return english.Plural(int(d/(24*time.Hour)), "day", "days")
	case d >= time.Hour:
		return english.Plural(int(d/time.Hour), "hour", "hours")
	}
	return english.Plural(int(d/time.Minute), "minute", "minutes")
}
