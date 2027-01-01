package capture

// A round between full passes looks only at what can have changed: each
// agent's folders, its live session's transcript, the transcripts written
// in the last HotFor, and the subagent folders of those sessions. A folder
// whose time moved is listed again; every other file keeps what the last
// listing said of it. So a round's looks follow what the agents do, not
// how many transcripts the runtime keeps, and the full pass, every
// FullEvery, finds what the quick ones could not: a session written again
// after it went quiet, a first subagent folder, and the files Claude
// removed, which only a whole listing sweeps.

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// FullEvery is how often a round lists every transcript, when Options sets
// none.
const FullEvery = 3 * time.Minute

// HotFor is how long after it was last written a transcript is looked at
// each round, when Options sets none.
const HotFor = 15 * time.Minute

// listing is what the last listing of one agent's folders found: its
// folders, the time each folder had when it was listed, the subagent
// folders' among them, and the transcripts in them.
type listing struct {
	folders     []string
	stamps      map[string]time.Time
	mains, subs []spec.TranscriptEntry
}

// fullDue is whether this round lists every transcript: the first, one
// FullEvery after the last full one, and one whose agents' folders are not
// those listed.
func (f *Feed) fullDue(agents []Agent, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lastFull.IsZero() || now.Sub(f.lastFull) >= cmp.Or(f.o.FullEvery, FullEvery) || len(agents) != len(f.kept) {
		return true
	}
	for _, a := range agents {
		if l, ok := f.kept[a.Name]; !ok || !slices.Equal(l.folders, a.Folders) {
			return true
		}
	}
	return false
}

// keepAll keeps what a full pass listed of each agent, its folders' times
// read before, so a change between the two is seen by the next round.
func (f *Feed) keepAll(agents []Agent, stamps []map[string]time.Time, files []entry, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept, f.lastFull = map[string]*listing{}, now
	for i, a := range agents {
		f.kept[a.Name] = &listing{folders: a.Folders, stamps: stamps[i]}
	}
	for _, e := range files {
		l := f.kept[e.agent]
		if e.sub {
			l.subs = append(l.subs, e.TranscriptEntry)
		} else {
			l.mains = append(l.mains, e.TranscriptEntry)
		}
	}
}

// stamps is the time of each of folders now, zero for one that is not
// there, and whether every one was read.
func (f *Feed) stamps(folders []string) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	var err error
	for _, d := range folders {
		st, e := f.o.Reader.Stat(d)
		switch {
		case errors.Is(e, fs.ErrNotExist):
			out[d] = time.Time{}
		case e != nil:
			err = errors.Join(err, e)
		default:
			out[d] = st.Mod
		}
	}
	return out, err
}

// quick is every agent's transcripts as this round finds them, without
// listing a folder whose time did not move, changed first and newest first.
func (f *Feed) quick(agents []Agent, now time.Time) ([]entry, []string) {
	var files []entry
	var out []string
	hot := f.hotSince(now)
	for _, a := range agents {
		f.mu.Lock()
		l := f.kept[a.Name]
		f.mu.Unlock()
		if err := f.look(a, l, hot); err != nil {
			out = append(out, fmt.Sprintf("the transcripts of %s: %v", a.Name, err))
		}
		for _, e := range l.mains {
			files = append(files, entry{TranscriptEntry: e, agent: a.Name})
		}
		for _, e := range l.subs {
			files = append(files, entry{TranscriptEntry: e, agent: a.Name, sub: true})
		}
	}
	f.mark(files, f.refusing())
	return files, out
}

// hotSince is when a transcript was last written at the earliest for a round at now to look at it.
func (f *Feed) hotSince(now time.Time) time.Time { return now.Add(-cmp.Or(f.o.HotFor, HotFor)) }

// refusing is the path of each file a note of which the record refused, by
// the keys the last full pass read: the cache, given it again, reads it
// again from where the record holds it.
func (f *Feed) refusing() map[string]bool {
	ids := f.feeder.Refusing()
	if len(ids) == 0 {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for path, id := range f.keys {
		if ids[id] {
			out[path] = true
		}
	}
	return out
}

// look brings l, agent a's listing, to what is there now: all of it listed
// again where one of a's folders changed, else the live and hot
// transcripts looked at, and a hot session's subagent folder listed again
// where its time moved.
func (f *Feed) look(a Agent, l *listing, hot time.Time) error {
	now, err := f.stamps(a.Folders)
	if err != nil || !sameTimes(now, l.stamps, a.Folders) {
		mains, subs, lerr := f.o.Reader.List(a.Folders)
		l.stamps, l.mains, l.subs = now, mains, subs
		f.own(a.Name, mains)
		return errors.Join(err, lerr)
	}
	isHot := func(e spec.TranscriptEntry) bool { return !e.Mod.Before(hot) || e.Path == a.Live }
	var errs []error
	l.mains, errs = f.restat(l.mains, isHot, errs)
	errs = f.subFolders(l, isHot, errs)
	l.subs, errs = f.restat(l.subs, isHot, errs)
	return errors.Join(errs...)
}

// subFolders lists again each subagent folder of a hot session of l whose
// time moved since it was last listed, or that was not listed since its
// session was hot, and adds what could not be read to errs.
func (f *Feed) subFolders(l *listing, isHot func(spec.TranscriptEntry) bool, errs []error) []error {
	var dirs []string
	for _, m := range l.mains {
		if !isHot(m) {
			continue
		}
		session := strings.TrimSuffix(m.Path, ".jsonl") + string(filepath.Separator)
		for _, s := range l.subs {
			if strings.HasPrefix(s.Path, session) {
				dirs = append(dirs, filepath.Dir(s.Path))
			}
		}
	}
	slices.Sort(dirs)
	for _, d := range slices.Compact(dirs) {
		st, err := f.o.Reader.Stat(d)
		if err == nil && st.Mod.Equal(l.stamps[d]) {
			continue
		}
		found, _, lerr := f.o.Reader.List([]string{d})
		if lerr != nil {
			errs = append(errs, lerr)
			continue
		}
		l.subs = append(slices.DeleteFunc(l.subs, func(s spec.TranscriptEntry) bool { return filepath.Dir(s.Path) == d }), found...)
		if err == nil {
			l.stamps[d] = st.Mod
		}
	}
	return errs
}

// restat is es with each hot one looked at again, one that went dropped,
// and what could not be looked at added to errs.
func (f *Feed) restat(es []spec.TranscriptEntry, hot func(spec.TranscriptEntry) bool, errs []error) ([]spec.TranscriptEntry, []error) {
	out := es[:0]
	for _, e := range es {
		if hot(e) {
			st, err := f.o.Reader.Stat(e.Path)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				continue
			case err != nil:
				errs = append(errs, err)
			default:
				e.Mod, e.Size = st.Mod, st.Size
			}
		}
		out = append(out, e)
	}
	return out, errs
}

// own keeps each of mains' sessions as agent's.
func (f *Feed) own(agent string, mains []spec.TranscriptEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range mains {
		f.owner[strings.TrimSuffix(filepath.Base(m.Path), ".jsonl")] = agent
	}
}

// mark sets each of files' changed, one in again among them, and orders
// them what changed first, newest first: a bound spent on files already fed
// starves none.
func (f *Feed) mark(files []entry, again map[string]bool) {
	f.mu.Lock()
	for i := range files {
		files[i].changed = f.read[files[i].Path] != stamp{files[i].Mod, files[i].Size} || again[files[i].Path]
	}
	f.mu.Unlock()
	slices.SortStableFunc(files, func(a, b entry) int {
		if a.changed != b.changed {
			if a.changed {
				return -1
			}
			return 1
		}
		return b.Mod.Compare(a.Mod)
	})
}

// sameTimes is whether a and b give every folder of folders one time.
func sameTimes(a, b map[string]time.Time, folders []string) bool {
	for _, d := range folders {
		x, okx := a[d]
		y, oky := b[d]
		if okx != oky || !x.Equal(y) {
			return false
		}
	}
	return true
}
