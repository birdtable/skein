package capture

// What the cache keeps of a transcript is for reading it on, and the record
// holds the same as a checkpoint. So a transcript gone quiet is let go of,
// and the ones quiet longest where what is kept takes more than Keep. One
// goes only once the record answers that it can be read on from where the
// cache stands: its notes are put, none was refused, and its state was not
// too large to keep. From then it is as a file the record held when the
// worker started: no pass gives it to the cache until it changes, and then
// the cache goes on from the checkpoint.

import (
	"context"
	"slices"
	"time"
)

// KeepBytes is about how many bytes of memory what a Feed keeps of the
// transcripts may take, when Options sets none: some 1,500 sessions'.
const KeepBytes = 32 << 20

// letQuietGo lets go of each of files no round between full passes would
// look at.
func (f *Feed) letQuietGo(ctx context.Context, agents []Agent, files []entry, now time.Time) {
	live := map[string]bool{}
	for _, a := range agents {
		live[a.Live] = true
	}
	hot := f.hotSince(now)
	for _, e := range files {
		if e.Mod.Before(hot) && !live[e.Path] {
			f.letGo(ctx, e.Path)
		}
	}
}

// keepUnder puts what waits and lets go of the transcripts written least
// recently until what is kept takes at most keep bytes, none is left, or
// end.
func (f *Feed) keepUnder(ctx context.Context, keep int64, end time.Time) {
	ctx, cancel := context.WithTimeout(ctx, max(end.Sub(f.o.Now()), time.Second))
	defer cancel()
	if f.feeder.Flush(ctx) != nil {
		return // the round's own put says why
	}
	f.mu.Lock()
	paths := make([]string, 0, len(f.given))
	for p := range f.given {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int { return f.read[a].mod.Compare(f.read[b].mod) })
	f.mu.Unlock()
	for _, p := range paths {
		if f.cache.Bytes() <= keep || ctx.Err() != nil {
			return
		}
		f.letGo(ctx, p)
	}
}

// letGo has the cache let go of the transcript at path, where the record
// says it holds it as far as the cache read it, with the state to go on.
func (f *Feed) letGo(ctx context.Context, path string) {
	f.mu.Lock()
	given, as := f.given[path], f.read[path]
	f.mu.Unlock()
	at, kept := f.cache.At(path)
	if !given || !kept {
		return
	}
	id, err := f.o.Reader.Identify(path)
	if err != nil {
		return // the next pass says what fails
	}
	if held, ok, err := f.feeder.Where(ctx, id); err != nil || !ok || held != at {
		return
	}
	f.cache.Drop(path)
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.given, path)
	f.whole[path] = as
}
