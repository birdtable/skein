// Package capture is the Host's capture of what its sessions' transcripts
// say: the calls and their tokens, put in the fleet's record as the
// worker's rounds run, so a budget or a context is read from rows no one
// had to ask for. The parse, the resolve and the write are
// internal/app/factfeed's; this package says which files, in what order,
// for how long, and what it could not read.
package capture

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/app/factfeed"
	"github.com/birdtable/skein/internal/facts/event"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MostNamed is the most unread files a pass names: the rest are counted.
const MostNamed = 3

// An Agent is a roster agent and the folders its sessions' transcripts are
// in. Only these folders are read: a session no agent of the fleet holds a
// folder for is read by no one, and no row of an agent's is made of it.
type Agent struct {
	Name    string
	Folders []string
	// Live is the transcript of the agent's session now, as its binding
	// names it, "" for none: looked at each round, however long it was quiet.
	Live string
}

// Options are a Feed's: the fleet's record, the runtime's transcripts and
// how long a pass may run.
type Options struct {
	Project string
	Rows    spec.FactRows
	Reader  spec.TranscriptReader
	Machine string // the machine reading, the local one when empty
	// Bound is the longest a pass reads for, the rest left to the next.
	Bound func() time.Duration
	// FullEvery is how often a pass lists every transcript, and HotFor how
	// long after its last write a transcript is looked at each pass between
	// (quick.go): FullEvery and HotFor where zero.
	FullEvery, HotFor time.Duration
	// Keep is about how many bytes of memory what is kept of the transcripts
	// may take (letgo.go): KeepBytes where zero.
	Keep int64
	Now  func() time.Time
	// After is how long the Feeder holds a note no pass flushed: FlushAfter when zero.
	After time.Duration
	// Cache is skein's cache folder, where each pass keeps its Progress for
	// status, as ProgressName, through the build's spec.Measures; none is
	// kept where it is empty.
	Cache string
}

// ProgressName is the name a pass keeps its Progress under, in the
// fleet's folder of skein's cache.
const ProgressName = "intake.json"

// A Feed reads a fleet's transcripts a pass at a time.
type Feed struct {
	o      Options
	feeder *factfeed.Feeder
	cache  spec.TranscriptFeed
	mu     sync.Mutex
	owner  map[string]string // session -> agent
	read   map[string]stamp  // path -> the file as a pass last gave it to the cache
	// progress is how far the last pass found the fleet's history taken in
	progress Progress
	// kept is what the last listing of each agent's folders found, and
	// lastFull when the last pass listed them all (quick.go).
	kept     map[string]*listing
	lastFull time.Time
	// whole is each file the record holds as far as it can be read and the
	// cache keeps nothing of, as it was then: the cache is given it once it
	// changes
	whole map[string]stamp
	// given is each file the cache was given and did not let go of since:
	// what became of its notes is the cache's to learn
	given map[string]bool
	// keys is each file's device and inode, by its path, as the last full
	// pass read them
	keys map[string][2]uint64
	// begin makes the feeder and the cache, and afresh is that the next
	// pass is to: Afresh's
	begin  func()
	afresh atomic.Bool
}

// Progress is how much of a fleet's history its record holds, as the last
// pass found it: Of the transcripts the pass listed, Taken were read to
// their size and put in the record, none of them still waiting in the
// feeder, and TakenBytes of OfBytes their sizes. Waiting is how many
// files' notes wait for a put, and Longest how long the oldest of them
// has. A pass that read everything there is has Taken equal to Of.
type Progress struct {
	Taken      int           `json:"taken"`
	Of         int           `json:"of"`
	TakenBytes int64         `json:"takenBytes"`
	OfBytes    int64         `json:"ofBytes"`
	Waiting    int           `json:"waiting"`
	Longest    time.Duration `json:"longestWait"`
	At         time.Time     `json:"at"` // when the pass ended; zero before the first
}

// Progress is how far the last pass found the history taken in.
func (f *Feed) Progress() Progress {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.progress
}

// New is a Feed of o. Its feeder lives as long as the Feed and ctx's values.
func New(ctx context.Context, o Options) *Feed {
	o.Machine = cmp.Or(o.Machine, event.LocalMachine())
	f := &Feed{o: o, owner: map[string]string{}}
	f.begin = func() {
		f.read, f.whole, f.given = map[string]stamp{}, map[string]stamp{}, map[string]bool{}
		f.kept, f.keys, f.lastFull = nil, nil, time.Time{}
		f.feeder = factfeed.New(ctx, factfeed.Options{Rows: o.Rows, Fleets: func() []string { return []string{o.Project} },
			Resolve: f.resolve, Machine: o.Machine, After: o.After,
			Read: spec.FactRead{Format: o.Reader.CheckpointVersion(), Steps: o.Reader.MaxSteps(), Messages: o.Reader.MaxMessages()}})
		f.cache = o.Reader.NewFeed(f.feeder)
	}
	f.begin()
	return f
}

// Afresh has the next pass begin as a new Feed's does, asking the record
// where it holds each file: the record may be another than the one f put its
// facts in, as after a restore, and a file read to its end there may stand
// further back here. A nil Feed has none to begin.
func (f *Feed) Afresh() {
	if f != nil {
		f.afresh.Store(true)
	}
}

// again begins afresh where Afresh asked it. What the feeder still held is
// put as far as the record takes it within bound, and else read again.
func (f *Feed) again(ctx context.Context, bound time.Duration) {
	if !f.afresh.Swap(false) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, max(bound, time.Second))
	defer cancel()
	_ = f.feeder.Close(ctx) //nolint:errcheck // what was not put is read again from where the record stands
	f.mu.Lock()
	defer f.mu.Unlock()
	f.begin()
}

// resolve is the agent a session belongs to: one found in an agent's own
// folders, and no one's otherwise, never a guess.
func (f *Feed) resolve(session string) (string, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.owner[session]
	return f.o.Project, a, ok
}

// A stamp is a file as a pass last gave it to the cache: it orders the files of a pass, it
// never keeps one from the cache, which alone knows what the record refused.
type stamp struct {
	mod  time.Time
	size int64
}

type entry struct {
	spec.TranscriptEntry
	agent   string
	sub     bool
	changed bool
}

// Round is one pass over agents' transcripts: the files that changed since
// it last read them, newest first, until the bound, then one put. Every
// FullEvery it lists every transcript and gives each to the cache; between,
// it looks only at what can have changed (quick.go) and gives the cache what
// did. It never stops on a file it cannot read. It says, in lines for status
// and the report, what it left unread: a file it could not read, a backlog
// the bound cut, a put that failed. A pass that says nothing read
// everything there is.
func (f *Feed) Round(ctx context.Context, agents []Agent) []string {
	f.again(ctx, f.o.Bound())
	var files []entry
	var out []string
	now := f.o.Now()
	full := f.fullDue(agents, now)
	if full {
		stamps := make([]map[string]time.Time, len(agents))
		for i, a := range agents {
			stamps[i], _ = f.stamps(a.Folders) //nolint:errcheck // a folder not read has no time kept, so the next pass lists it again
		}
		files, out = f.list(agents)
		f.keepAll(agents, stamps, files, now)
	} else {
		files, out = f.quick(agents, now)
	}
	bound := f.o.Bound()
	failed, later := f.feedAll(ctx, files, bound, full)
	// the put is held to the bound too: a record that does not answer does not hold the round
	putCtx, cancel := context.WithTimeout(ctx, max(bound, time.Second))
	defer cancel()
	if err := f.feeder.Flush(putCtx); err != nil {
		out = append(out, "the transcripts' calls were not put in the record: "+err.Error())
	} else if full {
		f.letQuietGo(putCtx, agents, files, now)
	}
	f.count(files)
	f.keep()
	if n := len(failed); n > 0 {
		named := failed[:min(n, MostNamed)]
		out = append(out, fmt.Sprintf("%d transcript(s) could not be read: %s", n, strings.Join(named, "; ")))
	}
	if later > 0 {
		out = append(out, fmt.Sprintf("%d transcript(s) wait for the next round: the pass reads for %s at most", later, bound))
	}
	return out
}

// count keeps how many of files the record holds as they are now: read
// to their size and no note of them waiting for a put.
func (f *Feed) count(files []entry) {
	now := f.o.Now()
	waiting := f.feeder.Waiting()
	p := Progress{Of: len(files), At: now}
	p.Waiting, p.Longest = f.feeder.Queue(now)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range files {
		p.OfBytes += e.Size
		if f.read[e.Path] == (stamp{e.Mod, e.Size}) && !waiting[e.Path] {
			p.Taken++
			p.TakenBytes += e.Size
		}
	}
	f.progress = p
}

// keep puts the last pass's Progress in the fleet's folder of o.Cache;
// none is kept where no cache or no measures is wired, which status reads
// as none kept.
func (f *Feed) keep() {
	if f.o.Cache == "" {
		return
	}
	if m, err := spec.WiredMeasures(f.o.Cache); err == nil {
		_ = m.KeepMeasure(f.o.Project, ProgressName, f.Progress()) //nolint:errcheck // a pass's progress not kept is the last one kept, or none; the pass ran
	}
}

// list is every agent's transcripts, changed first and newest first, who owns each session,
// and one sweep over every agent's files and folders: agents may share a folder, and a sweep
// per agent would drop the rows of a file another agent's folder holds.
func (f *Feed) list(agents []Agent) ([]entry, []string) {
	var files []entry
	var out []string
	var seen []transcriptfact.FileID
	var under []string
	whole := true
	keys := map[string][2]uint64{}
	for _, a := range agents {
		mains, subs, err := f.o.Reader.List(a.Folders)
		if err != nil {
			out = append(out, fmt.Sprintf("the transcripts of %s: %v", a.Name, err))
		}
		f.own(a.Name, mains)
		ids, ok := f.ids(keys, mains, subs)
		whole = whole && ok && err == nil
		seen, under = append(seen, ids...), append(under, a.Folders...)
		for _, e := range mains {
			files = append(files, entry{TranscriptEntry: e, agent: a.Name})
		}
		for _, e := range subs {
			files = append(files, entry{TranscriptEntry: e, agent: a.Name, sub: true})
		}
	}
	if whole && len(under) > 0 {
		slices.Sort(under)
		f.feeder.Sweep(seen, slices.Compact(under))
	}
	f.mu.Lock()
	f.keys = keys
	f.mu.Unlock()
	f.mark(files, nil)
	return files, out
}

// feedAll gives the cache each file until the bound, and says the files it could not read and how
// many changed ones the bound left. The cache decides what is new in a file and learns from the
// feeder which notes the record refused, so in a full pass a file that did not change is still
// given to it; between full passes only one that changed is. A file the cache was never given is
// first asked of the record (held): one held to its end is not the cache's until it changes, so a
// worker just started asks for no history of a transcript that gained nothing.
func (f *Feed) feedAll(ctx context.Context, files []entry, bound time.Duration, all bool) (failed []string, later int) {
	end := f.o.Now().Add(bound)
	over := false // what is kept stayed over Keep when it was last made less: not tried again this round
	for _, e := range files {
		if !all && !e.changed {
			continue
		}
		if !f.o.Now().Before(end) {
			if e.changed {
				later++
			}
			continue
		}
		held, err := f.held(ctx, e)
		if err == nil && !held {
			err = f.cache.Feed(e.Path)
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", e.Path, err))
			continue
		}
		f.mu.Lock()
		f.read[e.Path] = stamp{e.Mod, e.Size}
		f.mu.Unlock()
		if keep := cmp.Or(f.o.Keep, KeepBytes); !over && f.cache.Bytes() > keep {
			f.keepUnder(ctx, keep/2, end)
			over = f.cache.Bytes() > keep
		}
	}
	return failed, later
}

// held is whether the record holds e to its end and the cache keeps nothing of it: asked of the
// record once, and again only when e changed since. A file it is not is the cache's from here on.
func (f *Feed) held(ctx context.Context, e entry) (bool, error) {
	at := stamp{e.Mod, e.Size}
	f.mu.Lock()
	given, was := f.given[e.Path], f.whole[e.Path]
	f.mu.Unlock()
	if given || was == at {
		return !given, nil
	}
	id, err := f.o.Reader.Identify(e.Path)
	whole := false
	if err == nil && id.Size == e.Size { // one written since its listing is read, and says what fails
		if whole, err = f.feeder.Whole(ctx, id); err != nil {
			return false, fmt.Errorf("the index: %w", err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if whole {
		f.whole[e.Path] = at
	} else {
		delete(f.whole, e.Path)
		f.given[e.Path] = true
	}
	return whole, nil
}

// ids are the files' keys, whole where every one has one, each device and
// inode kept in keys by its path.
func (f *Feed) ids(keys map[string][2]uint64, lists ...[]spec.TranscriptEntry) ([]transcriptfact.FileID, bool) {
	var out []transcriptfact.FileID
	for _, l := range lists {
		for _, e := range l {
			id, err := f.o.Reader.FileID(e.Path)
			if err != nil {
				return nil, false
			}
			id.Machine = f.o.Machine // a sweep keeps the files of its machine, by their keys
			keys[e.Path] = [2]uint64{id.Dev, id.Ino}
			out = append(out, id)
		}
	}
	return out, true
}
