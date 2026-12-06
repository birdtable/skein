package read

// History from the transcripts, as far back as they reach. The hook
// events are the other source, and history does not read them by bucket,
// so a period the transcripts do not reach is a gap, labelled, never
// quiet.

import (
	"context"
	"fmt"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
)

// Buckets are the sizes a history is cut into. Every boundary is UTC's.
var Buckets = map[string]time.Duration{"minute": time.Minute, "hour": time.Hour, "day": 24 * time.Hour}

// History is /api/v1/p/<project>/history over a window, in buckets.
func (r *Reader) History(ctx context.Context, name string, win Window, bucket string) (api.History, error) {
	w := r.world(ctx)
	win, err := w.window(win, r.cfg.claudeDirs()...)
	if err != nil {
		return api.History{}, err
	}
	if bucket == "" {
		bucket = "hour"
	}
	size, ok := Buckets[bucket]
	if !ok {
		return api.History{}, Fail(ErrBadRequest, "bucket %q is not minute, hour or day", bucket)
	}
	start := win.From.Truncate(size)
	if n := (win.To.Sub(start) + size - 1) / size; n > api.MaxBuckets {
		return api.History{}, Fail(ErrPageLimit, "%d %s buckets, and one answer holds at most %d", n, bucket, api.MaxBuckets)
	}
	p, err := w.open(name, win.From)
	if err != nil {
		return api.History{}, err
	}
	h := api.History{Schema: api.Schema, Project: name, From: win.From, To: win.To, Bucket: bucket, Buckets: []api.Bucket{},
		Unread: []api.Unread{unread("the states at each bucket's end", api.FromHook, "they rebuild from the hook events by bucket, which history does not read (G-638)")}}
	h.Range.Spool, h.Range.Transcript = p.spoolFrom, p.oldestTranscript()
	// The transcripts reach back to the oldest one still there. Claude
	// sweeps those older than cleanupPeriodDays, so before it a bucket has
	// no source: a gap, labelled, never quiet.
	if o := h.Range.Transcript; o != nil {
		h.Unread = append(h.Unread, unread("history before "+o.Format(time.RFC3339), api.FromTranscript,
			fmt.Sprintf("no data: the oldest transcript left starts there, and Claude keeps them %d days (cleanupPeriodDays)", r.cleanup(r.cfg.claudeDirs()...))))
	}
	if p.spool {
		h.Unread = append(h.Unread, unread("history from the spool", api.FromHook, "history does not read the hook events by bucket (G-638)"))
	} else {
		h.Unread = append(h.Unread, unread("history from the spool", api.FromHook, "no data: the project has no spool"))
	}
	for t := start; t.Before(win.To); t = t.Add(size) {
		b := api.Bucket{Start: t, Sources: []api.Source{}, States: map[string]int{}}
		if o := h.Range.Transcript; o != nil && t.Add(size).After(*o) {
			b.Sources, b.Tokens = append(b.Sources, api.FromTranscript), &api.TokenCount{}
		}
		h.Buckets = append(h.Buckets, b)
	}
	p.fill(h.Buckets, win, size)
	h.Events = p.events(win.From, win.To, 500)
	return h, nil
}

// oldestTranscript is when the oldest transcript still there begins: the
// one last written longest ago, which a window may not have read, is read
// for its first line.
func (p *project) oldestTranscript() *time.Time {
	var oldest *time.Time
	for _, ag := range p.agents {
		files := ag.files
		if ag.oldest != "" {
			if f, err := p.w.r.tx.Read(ag.oldest); err == nil {
				files = append(files[:len(files):len(files)], f)
			}
		}
		for _, f := range files {
			if !f.First.IsZero() && (oldest == nil || f.First.Before(*oldest)) {
				t := f.First
				oldest = &t
			}
		}
	}
	return oldest
}

// fill adds each minute's turns and tokens, and each message, to the
// bucket it falls in. A bucket with no source stays without a count.
func (p *project) fill(buckets []api.Bucket, win Window, size time.Duration) {
	index := map[int64]*api.Bucket{}
	for i := range buckets {
		index[buckets[i].Start.Unix()] = &buckets[i]
	}
	at := func(t time.Time) *api.Bucket {
		if t.Before(win.From) || !t.Before(win.To) {
			return nil
		}
		return index[t.Truncate(size).Unix()]
	}
	for _, ag := range p.agents {
		for _, f := range append(append(ag.files[:0:0], ag.files...), ag.subs...) {
			if f.Last.Before(win.From) || f.First.After(win.To) {
				continue
			}
			for m, v := range f.Minutes {
				if b := at(time.Unix(m*60, 0).UTC()); b != nil && b.Tokens != nil {
					b.Turns += v.Turns
					addTokens(b.Tokens, v.Tokens)
				}
			}
		}
	}
	for _, m := range p.msgs {
		if b := at(m.at); b != nil && b.Tokens != nil {
			b.Messages++
		}
	}
}
