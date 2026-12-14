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
	// Weigh is what a folder weighs, and whether that is a kept weight and
	// not a fresh walk (Weights.Weigh); nil walks every folder fresh.
	Weigh Weigher
}

// A Weigher is what path weighs, and whether the weight is a kept one, not
// a fresh walk.
type Weigher func(path string) (w agentdir.Weight, kept bool, err error)

// An Item is one thing a plan weighed: a roster agent's scratch or tmp entry, or
// an agent's whole folder.
type Item struct {
	Agent string
	Path  string
	// Orphan is a folder no roster names (or remove's).
	Orphan bool
	// Bytes are the disk its files take; Touched is when it was last
	// written.
	Bytes   int64
	Touched time.Time
	Delete  bool
	Why     string
	// repos are the repositories in it; kept is whether its weight is a
	// kept one (Weights), not a fresh walk.
	repos []string
	kept  bool
}

// Plan is every item of o.Agents and whether it goes, and why. A missing
// agents folder is nothing to prune; one that can't be listed is an error.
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
	}
	return out, nil
}

// held are the folders of a roster agent that are pruned by age: its
// scratch and its TMPDIR.
func held() []string { return []string{"scratch", "tmp"} }

// agent is the items of one agent's folder.
func agent(ctx context.Context, o Options, name string) []Item {
	dir := filepath.Join(o.Agents, name)
	orphan := (o.Gone && o.Only == name) || (!o.Gone && (o.Named == nil || !o.Named(name)))
	var items []Item
	if orphan {
		items = []Item{o.weigh(Item{Agent: name, Path: dir, Orphan: true})}
	} else {
		for _, sub := range held() {
			at := filepath.Join(dir, sub)
			ents, err := agentdir.List(at)
			if err != nil {
				return []Item{{Agent: name, Path: at, Why: "could not be read, so it stays: " + err.Error()}}
			}
			for _, e := range ents {
				items = append(items, o.weigh(Item{Agent: name, Path: filepath.Join(at, e.Name)}))
			}
		}
	}
	if !slices.ContainsFunc(items, func(it Item) bool { return it.Why == "" }) {
		return items
	}
	if live, why := o.live(ctx, name); live || why != "" {
		it := o.weigh(Item{Agent: name, Path: dir, Orphan: orphan, Why: name + " runs now, and a live agent's folder is its own (R3)"})
		if why != "" {
			it.Why = fmt.Sprintf("could not tell whether %s runs, so its folder stays (R5): %s", name, why)
		}
		return []Item{it}
	}
	for i := range items {
		items[i] = o.decide(ctx, items[i])
		if items[i].Delete && items[i].kept {
			// a kept weight may be older than the folder's newest file: what
			// goes is decided again on a fresh walk
			again := Item{Agent: items[i].Agent, Path: items[i].Path, Orphan: items[i].Orphan}
			items[i] = o.decide(ctx, Options{}.weigh(again))
		}
	}
	return items
}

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
	if why := o.unsaved(ctx, it); why != "" {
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

// unsaved is what of the repositories in it is not committed or not
// pushed, or could not be read; "" for nothing.
func (o Options) unsaved(ctx context.Context, it Item) string {
	var why []string
	for _, r := range it.repos {
		name, _ := filepath.Rel(filepath.Dir(it.Path), r) //nolint:errcheck // r is under it.Path
		if o.Git == nil {
			why = append(why, name+" is a repository, and no git reader was handed in")
			continue
		}
		w, err := o.Git.Status(ctx, r)
		switch {
		case err != nil:
			why = append(why, fmt.Sprintf("%s's git status could not be read: %v", name, err))
		case w.Dirty != nil && *w.Dirty > 0:
			why = append(why, fmt.Sprintf("%s has %s not committed", name, english.Plural(*w.Dirty, "path", "paths")))
		case w.Unpushed != nil && *w.Unpushed > 0:
			why = append(why, fmt.Sprintf("%s has %s no remote holds", name, english.Plural(*w.Unpushed, "commit", "commits")))
		case w.Clean() != spec.Yes:
			why = append(why, fmt.Sprintf("%s's git status did not say what is unsaved: %s", name, w.Why))
		}
	}
	return strings.Join(why, "; ")
}

// weigh is it with its size, when its newest file was written and the
// repositories in it, through o.Weigh, else a fresh walk; an item that
// can't be walked says so and stays.
func (o Options) weigh(it Item) Item {
	weigh := o.Weigh
	if weigh == nil {
		weigh = fresh
	}
	w, kept, err := weigh(it.Path)
	if err != nil {
		it.Why = "could not be read, so it stays: " + err.Error()
		return it
	}
	it.Bytes, it.Touched, it.repos, it.kept = w.Bytes, w.Touched, w.Repos, kept
	return it
}

// fresh is path's weight from a walk of it.
func fresh(path string) (agentdir.Weight, bool, error) {
	w, err := agentdir.Weigh(path)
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
