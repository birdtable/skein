package transcript

// An agent's context, read from its transcripts: the one written last in
// its folders, and its session's own, never one another agent's session
// holds. skein-engine answers this for the CLI, and the view reads it in
// the same process.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ContextOf is the package's ContextOf.
func (Reader) ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	return ContextOf(homes, q, at)
}

// ContextOf is q's agent's context at at: the context at its last reply,
// and its rise. Context is nil, with Unread saying why, never 0, where no
// transcript holds a reply, or q names a session whose own transcript is not
// in its folders: another one there is not its session's.
func ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	out := spec.ContextReading{Agent: q.Agent}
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
		used, last, ok := contextIn(p)
		if ok && earlier(last, at).Unix() > bestAt {
			out.Context, bestAt = new(int(used)), earlier(last, at).Unix()
		}
	}
	if out.Context == nil {
		out.Unread = "no reply in its transcripts"
	}
	out.Rise = riseIn(paths, q, at)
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

// chosen are the transcripts q's agent's context is read from: the one
// written last in its folders, and its session's own, never one of the
// sessions other agents hold; own is whether its session's is among them.
func chosen(homes []string, q spec.ContextAsk) (out []string, own bool, err error) {
	others := map[string]bool{}
	for _, o := range q.Others {
		others[o] = o != q.Session
	}
	var newest string
	var newestAt time.Time
	files, err := listMains(dirsOf(homes, q.Dir, q.Binding))
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		if others[id] {
			continue
		}
		if q.Session != "" && id == q.Session {
			out, own = append(out, f.path), true
			continue
		}
		if newest == "" || f.mod.After(newestAt) {
			newest, newestAt = f.path, f.mod
		}
	}
	if newest != "" {
		out = append(out, newest)
	}
	return out, own, err
}

// dirsOf are the folders an agent's transcripts can be in, under each
// config home in homes: its folder as written and with links followed,
// and the folder its binding's transcript is in.
func dirsOf(homes []string, dir string, b *spec.Binding) []string {
	var out []string
	resolved, err := filepath.EvalSymlinks(dir)
	for _, home := range homes {
		out = append(out, Dir(home, dir))
		if err == nil && resolved != dir {
			out = append(out, Dir(home, resolved))
		}
	}
	if b != nil && b.Transcript != "" {
		out = append(out, filepath.Dir(b.Transcript))
	}
	return out
}

type mainFile struct {
	path string
	mod  time.Time
}

// listMains are the sessions' own transcripts in dirs, each folder once
// where two resolve to one. A folder that is not there holds none; one
// that will not list is the error.
func listMains(dirs []string) ([]mainFile, error) {
	var out []mainFile
	var errs error
	seen := map[string]bool{}
	for _, d := range dirs {
		where := d
		if r, err := filepath.EvalSymlinks(d); err == nil {
			where = r
		}
		if seen[where] {
			continue
		}
		seen[where] = true
		entries, err := os.ReadDir(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		errs = errors.Join(errs, err)
		for _, en := range entries {
			if info, e := en.Info(); e == nil && !en.IsDir() && strings.HasSuffix(en.Name(), ".jsonl") {
				out = append(out, mainFile{filepath.Join(d, en.Name()), info.ModTime()})
			}
		}
	}
	return out, errs
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
