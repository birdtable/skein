package transcript

// An agent's context, read from its transcripts: the one written last in
// its folders, and its session's own, never one another agent's session
// holds. skein-engine answers this for the CLI, and the view reads it in
// the same process.

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ContextOf is the package's ContextOf, its rise read through r's memo
// where it has one (Rises), so a round reads only what each file gained
// since the last.
func (r Reader) ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	return contextOf(homes, q, at, r.Rises)
}

// ContextOf is q's agent's context at at: the context at its last reply,
// and its rise. Context is nil, with Unread saying why, never 0, where no
// transcript holds a reply, or q names a session whose own transcript is not
// in its folders: another one there is not its session's.
func ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	return contextOf(homes, q, at, nil)
}

// contextOf is ContextOf with its context and its rise read through memo
// where it is not nil.
func contextOf(homes []string, q spec.ContextAsk, at time.Time, memo *Rises) spec.ContextReading {
	out := spec.ContextReading{Agent: q.Agent}
	if q.Mode {
		out.Mode, out.ModeUnread = Mode(Folders(homes, q.Dir, boundTranscript(q.Binding)), q.Session)
	}
	if q.LastText {
		out.LastText, out.LastUnread = lastText(boundTranscript(q.Binding))
	}
	paths, own, err := chosen(homes, q)
	if q.Session != "" && !own {
		out.Unread = "no transcript of its session " + q.Session + " in its folders"
		if err != nil {
			out.Unread = "its transcripts' folder would not list: " + err.Error()
		}
		return out
	}
	if len(paths) == 0 {
		out.Unread = "no transcript in its folders"
		if err != nil {
			out.Unread = "its transcripts' folder would not list: " + err.Error()
		}
		return out
	}
	bestAt := int64(-1)
	for _, p := range paths {
		used, last, ok := memo.contextIn(p)
		if ok && earlier(last, at).Unix() > bestAt {
			out.Context, bestAt = new(int(used)), earlier(last, at).Unix()
		}
	}
	if out.Context == nil {
		out.Unread = "no reply in its transcripts"
	}
	out.Rise = riseIn(paths, q, at, memo)
	return out
}

// contextIn is the context at the last main-thread reply of the transcript
// at path, read from its end back, and when: the whole file read where that
// reply is further back than MaxTail.
func contextIn(path string) (int64, time.Time, bool) {
	t, err := ReadTail(path, false)
	if err == nil && t.Done {
		return t.Context, t.Last, t.HasContext
	}
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path its folder listing gave
	if err != nil {
		return 0, time.Time{}, false
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	p := NewParser(path)
	if p.Feed(f) != nil {
		return 0, time.Time{}, false
	}
	whole := p.File()
	c, ok := whole.Context(whole.Last)
	return c, whole.Last, ok
}

// chosen are the transcripts q's agent's context is read from: its
// session's own, and the one written last in its folders where that is
// written after it, never one of the sessions other agents hold; own is
// whether its session's is among them. An earlier session's transcript is
// never the reading of the one that runs, even before this one has a reply.
func chosen(homes []string, q spec.ContextAsk) (out []string, own bool, err error) {
	others := map[string]bool{}
	for _, o := range q.Others {
		others[o] = o != q.Session
	}
	var newest string
	var newestAt, ownAt time.Time
	files, err := Mains(Folders(homes, q.Dir, boundTranscript(q.Binding)))
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f.Path), ".jsonl")
		if others[id] {
			continue
		}
		if q.Session != "" && id == q.Session {
			out, own, ownAt = append(out, f.Path), true, f.Mod
			continue
		}
		if newest == "" || f.Mod.After(newestAt) {
			newest, newestAt = f.Path, f.Mod
		}
	}
	if newest != "" && (!own || newestAt.After(ownAt)) {
		out = append(out, newest)
	}
	return out, own, err
}

// boundTranscript is b's transcript, "" for no binding.
func boundTranscript(b *spec.Binding) string {
	if b == nil {
		return ""
	}
	return b.Transcript
}

// lastText is the last text of the transcript at path, read whole, and why
// it is "" where it could not be read.
func lastText(path string) (text, unread string) {
	if path == "" {
		return "", "no transcript bound"
	}
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path its binding gave
	if err != nil {
		return "", err.Error()
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	p := NewParser(path)
	if err := p.Feed(f); err != nil {
		return "", err.Error()
	}
	return p.File().LastText, ""
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
