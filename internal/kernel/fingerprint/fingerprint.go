// Package fingerprint keeps a fact with the stats of the files it was read
// from, and reads it again only when one of them moves: the one cache a
// fleet's config and its per-agent git facts are held in. A stat
// costs no process and no read of a file's contents, so asking whether a
// fact still stands is cheap where reading it is not.
package fingerprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"
	"time"
)

// Settle is how near a file's time may be to the moment its read began
// and a fact read from it still be kept: a filesystem's clock may tick in
// whole seconds, so a file changed that recently may change again and keep
// its size and its time.
const Settle = 2 * time.Second

// Stat is what the file or folder at a path is now, its contents unread.
type Stat func(path string) (fs.FileInfo, error)

// seen is one path as a print found it: there or not, and for a file its
// size, time and mode.
type seen struct {
	path  string
	there bool
	size  int64
	mod   time.Time
	mode  fs.FileMode
}

// A Print is what each of a set of paths read as just after a fact was
// read from them. A path not there is part of it too: a file that appears
// where a read looked for one moves it.
type Print struct {
	stat  Stat
	seen  []seen
	young string // the first path changed within Settle of the read's start, "" for none
}

// Take is the print of paths through stat, for a fact whose read began at
// began.
func Take(stat Stat, began time.Time, paths []string) Print {
	p := Print{stat: stat, seen: make([]seen, len(paths))}
	for i, path := range paths {
		s := look(stat, path)
		p.seen[i] = s
		if p.young == "" && s.there && !s.mod.Before(began.Add(-Settle)) {
			p.young = path
		}
	}
	return p
}

func look(stat Stat, path string) seen {
	st, err := stat(path)
	if err != nil {
		return seen{path: path}
	}
	return seen{path: path, there: true, size: st.Size(), mod: st.ModTime(), mode: st.Mode()}
}

// Settled is whether no path changed within Settle of the read's start,
// nor after it: only a settled print says a fact still stands.
func (p Print) Settled() bool { return p.young == "" }

// Moved is the first path that no longer reads as the print found it, and
// true, or "" and false where every path reads the same. A path whose stat
// fails reads as not there, so a file that can no longer be stat'd has
// moved. A print not settled has moved at its young path, and a print with
// no stat, the zero Print, has moved at "".
func (p Print) Moved() (string, bool) {
	if p.stat == nil {
		return "", true
	}
	if p.young != "" {
		return p.young, true
	}
	for _, s := range p.seen {
		if now := look(p.stat, s.path); now.there != s.there || now.size != s.size || !now.mod.Equal(s.mod) || now.mode != s.mode {
			return s.path, true
		}
	}
	return "", false
}

// After is the first path whose time is at or after, and true, or "" and
// false for none: whether what was read from them may have changed since at.
// A time within Settle before at counts, and a file taken away moves its
// folder's, so a print that holds the folder says that too.
func (p Print) After(at time.Time) (string, bool) {
	for _, s := range p.seen {
		if s.there && !s.mod.Before(at.Add(-Settle)) {
			return s.path, true
		}
	}
	return "", false
}

// Seen is p as its stats read, its young path dropped: a watch's baseline,
// whose Moved names a path only once its stat no longer reads as p found it.
// A file changed within Settle of the read moves a print for a cache, which
// must read it again, but not a watch's, which would fire on every print it
// is handed until the file is Settle old.
func (p Print) Seen() Print {
	p.young = ""
	return p
}

// savedPath is one path of a print as Save writes it.
type savedPath struct {
	Path  string      `json:"path"`
	There bool        `json:"there"`
	Size  int64       `json:"size"`
	Mod   time.Time   `json:"mod"`
	Mode  fs.FileMode `json:"mode"`
}

// Save is p for a file, to be read back by another process with Saved. A
// print not settled has already moved, so it is not one to save.
func (p Print) Save() ([]byte, error) {
	if !p.Settled() || len(p.seen) == 0 {
		return nil, errors.New("only a settled print of some path can be saved")
	}
	out := make([]savedPath, len(p.seen))
	for i, s := range p.seen {
		out[i] = savedPath{s.path, s.there, s.size, s.mod, s.mode}
	}
	return json.Marshal(out)
}

// Saved is the print Save wrote, its paths read again through stat. One of
// no path is refused: it would stand for ever.
func Saved(stat Stat, b []byte) (Print, error) {
	var in []savedPath
	if err := json.Unmarshal(b, &in); err != nil {
		return Print{}, fmt.Errorf("a saved print: %w", err)
	}
	if len(in) == 0 {
		return Print{}, errors.New("a saved print of no path")
	}
	p := Print{stat: stat, seen: make([]seen, len(in))}
	for i, s := range in {
		p.seen[i] = seen{s.Path, s.There, s.Size, s.Mod, s.Mode}
	}
	return p, nil
}

// Paths are the paths the print holds, in the order it took them.
func (p Print) Paths() []string {
	out := make([]string, len(p.seen))
	for i, s := range p.seen {
		out[i] = s.path
	}
	return out
}

// Kept holds one kind of fact by key, each with the print it rests on. It
// is safe for use by several goroutines; the facts it hands back are shared
// by every caller, so none may change one.
type Kept[K comparable, V any] struct {
	mu     sync.Mutex
	by     map[K]kept[V]
	hits   atomic.Int64
	misses atomic.Int64
}

type kept[V any] struct {
	v     V
	print Print
}

// Get is the fact at key: the one kept, while its print has not moved, or
// read's. A fact read from a print that is not settled is handed back and
// never kept, and a read that fails keeps nothing and drops what was kept.
// read is handed the moment its read began, for its Take.
func (k *Kept[K, V]) Get(key K, read func(began time.Time) (V, Print, error)) (V, error) {
	k.mu.Lock()
	was, ok := k.by[key]
	k.mu.Unlock()
	if ok {
		if _, moved := was.print.Moved(); !moved {
			k.hits.Add(1)
			return was.v, nil
		}
	}
	k.misses.Add(1)
	v, p, err := read(time.Now())
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil || !p.Settled() {
		delete(k.by, key)
		return v, err
	}
	if k.by == nil {
		k.by = map[K]kept[V]{}
	}
	k.by[key] = kept[V]{v: v, print: p}
	return v, nil
}

// Counts is how many Gets found their fact kept (hits) and how many read
// it (misses), since k was made.
func (k *Kept[K, V]) Counts() (hits, misses int64) { return k.hits.Load(), k.misses.Load() }
