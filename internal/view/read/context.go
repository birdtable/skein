package read

// An agent's context. Now's is its row's, which the fleet's round fills with
// the reading status prints, so the two never say different things. A past
// moment's is read here, from the transcripts.

import (
	"context"
	"errors"
	"sync"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// shownRows is what skein-engine holds of the agents for a screen, by name,
// or why it was not read.
type shownRows struct {
	once sync.Once
	rows map[string]spec.AgentShown
	err  error

	roundOnce sync.Once
	round     observed.Round
	roundErr  error
}

// paneRow is what name's pane is read from: its row, and when the fleet's
// last round ended, asked for once a request.
func (p *project) paneRow(name string) observed.PaneRow {
	rows, err := p.shownNow()
	p.shown.roundOnce.Do(func() {
		if p.w.r.cfg.LastRound == nil {
			p.shown.roundErr = errors.New("this view was started without a reader of it")
			return
		}
		p.shown.round, p.shown.roundErr = p.w.r.cfg.LastRound(p.f)
	})
	return observed.PaneRow{Pane: rows[name].Pane, Unread: err, Last: p.shown.round, LastUnread: p.shown.roundErr,
		Now: p.w.now, Grace: observed.BootGrace}
}

// shownNow is p's agents' rows, asked for once a request.
func (p *project) shownNow() (map[string]spec.AgentShown, error) {
	p.shown.once.Do(func() {
		if p.w.r.cfg.Shown == nil {
			p.shown.err = errors.New("this view was started without a reader of the agents' rows")
			return
		}
		rows, err := p.w.r.cfg.Shown(p.w.ctx, p.f.Project)
		if err != nil {
			p.shown.err = err
			return
		}
		p.shown.rows = make(map[string]spec.AgentShown, len(rows))
		for _, r := range rows {
			p.shown.rows[r.Agent] = r
		}
	})
	return p.shown.rows, p.shown.err
}

// shownContext is name's context as its row says it, nil where none does.
func (p *project) shownContext(name string) *spec.ShownContext {
	rows, _ := p.shownNow() //nolint:errcheck // contextsUnread says it
	return rows[name].Context
}

// contextsUnread is why the context of an agent that runs was not read: one
// line where no row was, else one for each such agent.
func (p *project) contextsUnread() []api.Unread {
	rows, err := p.shownNow()
	if err != nil {
		return []api.Unread{unread("the agents' context", api.FromTranscript, err.Error())}
	}
	var out []api.Unread
	for _, ag := range p.agents {
		if ag.rec == nil || ag.alive != spec.Yes {
			continue
		}
		switch c := rows[ag.a.Name].Context; {
		case c == nil:
			out = append(out, unread(ag.a.Name+"'s context", api.FromTranscript, "no round of its fleet has read it yet"))
		case c.Used == nil:
			out = append(out, unread(ag.a.Name+"'s context", api.FromTranscript, c.Why))
		}
	}
	return out
}

// transcriptDirs are the folders an agent's transcripts can be in, under
// each config home in homes, as the wired transcript reader names them
// (spec.TranscriptReader.Folders): none where no reader is wired.
func transcriptDirs(homes []string, dir string, b *spec.Binding) []string {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return nil
	}
	transcript := ""
	if b != nil {
		transcript = b.Transcript
	}
	return rd.Folders(homes, dir, transcript)
}

// contextAt is the context used at the last reply at or before at among
// files, and the file that reply is in: nil for none read.
func contextAt(files []*spec.TranscriptFile, at time.Time) (*int, *spec.TranscriptFile) {
	var used *int
	var best *spec.TranscriptFile
	var bestAt int64 = -1
	for _, f := range files {
		if f.First.After(at) {
			continue
		}
		if c, ok := f.Context(at); ok {
			if last := earlier(f.Last, at).Unix(); last > bestAt {
				used, best, bestAt = ptr(int(c)), f, last
			}
		}
	}
	return used, best
}

// tailOf is the transcript at path read from its end back, and how many
// bytes that read. A tail that stopped short of its answer, a reply
// further back than MaxTail, is the whole file read through the process's
// cache, so the answer is the one a whole read gives.
func tailOf(path string, mode bool) (spec.TranscriptTail, int64, error) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return spec.TranscriptTail{}, 0, err
	}
	t, err := rd.ReadTail(path, mode)
	if err != nil || t.Done {
		return t, t.Read, err
	}
	f, err := Transcripts.Read(path)
	if err != nil {
		return t, t.Read, err
	}
	c, ok := f.Context(f.Last)
	return spec.TranscriptTail{Last: f.Last, Context: c, HasContext: ok, Mode: f.Mode, Done: true, Read: t.Read}, t.Read, nil
}

// Transcripts is the process's one transcript cache, for a CLI that reads
// a transcript whole: read once, and then only what is appended.
var Transcripts spec.TranscriptCache = &wiredCache{}

// A wiredCache is the wired reader's cache, made at its first read: the
// wire runs after this package's variables. With no reader wired each read
// is that error, so the transcript is unread.
type wiredCache struct {
	store spec.TranscriptStore
	once  sync.Once
	c     spec.TranscriptCache
	err   error
}

func (w *wiredCache) cache() (spec.TranscriptCache, error) {
	w.once.Do(func() {
		rd, err := spec.WiredTranscripts()
		if err != nil {
			w.err = err
			return
		}
		w.c = rd.NewCache(w.store)
	})
	return w.c, w.err
}

// Read is the transcript at path as far as it is written now.
func (w *wiredCache) Read(path string) (*spec.TranscriptFile, error) {
	c, err := w.cache()
	if err != nil {
		return nil, err
	}
	return c.Read(path)
}

// Parsed is how many transcript bytes the cache has parsed.
func (w *wiredCache) Parsed() int64 {
	c, err := w.cache()
	if err != nil {
		return 0
	}
	return c.Parsed()
}

// readRecords is the session records in the folder dir.
func readRecords(ctx context.Context, dir string) ([]spec.SessionRead, error) {
	files, err := spec.WiredSessionFiles()
	if err != nil {
		return nil, err
	}
	return files.Records(ctx, dir)
}

// sentText is s's text, false for unread: read again from f's file where f
// does not hold it.
func sentText(f *spec.TranscriptFile, s spec.TranscriptSent) (string, bool) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return "", false
	}
	return rd.SentText(f, s)
}

// receivedText is r's text, as sentText is a send's.
func receivedText(f *spec.TranscriptFile, r spec.TranscriptReceived) (string, bool) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return "", false
	}
	return rd.ReceivedText(f, r)
}
