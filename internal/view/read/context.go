package read

// An agent's context, read from its transcripts. The view's snapshot and
// skein status both read it here, so the two never say different things.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// transcriptDirs are the folders an agent's transcripts can be in, under
// each config home in homes: its folder as written and with links
// followed, and the folder its binding's transcript is in.
func transcriptDirs(homes []string, dir string, b *spec.Binding) []string {
	var out []string
	resolved, err := filepath.EvalSymlinks(dir)
	for _, home := range homes {
		out = append(out, ProjectDir(home, dir))
		if err == nil && resolved != dir {
			out = append(out, ProjectDir(home, resolved))
		}
	}
	if b != nil && b.Transcript != "" {
		out = append(out, filepath.Dir(b.Transcript))
	}
	return out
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

// ContextNow is the context the agent working in dir used at its last
// reply, read from its transcripts under homes as the view reads it: the
// one written last, and session's own. nil when none holds a reply, which
// is unread, never 0. Each is read from its end back to its last
// reply, never whole. others are the session ids other agents of the
// roster hold: agents that share a dir share its transcripts folder, and the
// newest one there is another's, never this agent's.
func ContextNow(homes []string, dir string, b *spec.Binding, session string, others map[string]bool, now time.Time) *int {
	used, _ := contextNow(homes, dir, b, session, others, now)
	return used
}

// contextNow is ContextNow, and how many bytes of transcript it read.
func contextNow(homes []string, dir string, b *spec.Binding, session string, others map[string]bool, now time.Time) (*int, int64) {
	var used *int
	var read int64
	bestAt := int64(-1)
	for _, f := range agentMains(homes, dir, b, session, others) {
		t, n, err := tailOf(f.path, false)
		read += n
		if err != nil || !t.HasContext {
			continue
		}
		if last := earlier(t.Last, now).Unix(); last > bestAt {
			used, bestAt = new(int(t.Context)), last
		}
	}
	return used, read
}

// agentMains are the agent's transcripts a context is read from: the one
// written last in its folders, and session's own, never one of others'.
func agentMains(homes []string, dir string, b *spec.Binding, session string, others map[string]bool) []tfile {
	mains, _, _ := transcripts(transcriptDirs(homes, dir, b)) //nolint:errcheck // a folder that will not list holds no reply read
	mains = slices.DeleteFunc(mains, func(f tfile) bool {
		id := strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		return id != session && others[id]
	})
	newest := -1
	for i, f := range mains {
		if newest < 0 || f.mod.After(mains[newest].mod) {
			newest = i
		}
	}
	var out []tfile
	for i, f := range mains {
		if i == newest || session != "" && filepath.Base(f.path) == session+".jsonl" {
			out = append(out, f)
		}
	}
	return out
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

// ModeNow is the permission mode session, the agent working in dir, was
// last seen in, read off its own transcript under homes: what a session
// started outside skein runs in. unread says why it is "", never a
// guess.
func ModeNow(homes []string, dir string, b *spec.Binding, session string) (mode, unread string) {
	if session == "" {
		return "", "no session id"
	}
	mains, _, err := transcripts(transcriptDirs(homes, dir, b))
	for _, f := range mains {
		if filepath.Base(f.path) != session+".jsonl" {
			continue
		}
		t, _, rerr := tailOf(f.path, true)
		switch {
		case rerr != nil:
			return "", "its transcript could not be read"
		case t.Mode == "":
			return "", "its transcript names no permission mode"
		}
		return t.Mode, ""
	}
	if err != nil {
		return "", "its transcripts' folder could not be listed"
	}
	return "", "no transcript of session " + session
}
