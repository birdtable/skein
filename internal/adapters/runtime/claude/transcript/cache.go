package transcript

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Store keeps what parsers read between processes.
type Store = spec.TranscriptStore

// NoteEvery is how often a file that goes on growing is noted again: its
// first read at once, and a live session's appends at most this often, so
// a view's every tick is not a write.
const NoteEvery = time.Minute

// A Cache holds each transcript's parser, so a file is read once and a file
// that grows is read from where it stopped: a live session's transcript is
// appended to, never rewritten. A file that shrinks or is replaced is read
// again from its start, and one whose note the store refused from where
// the store holds it. It holds at most max files, and past that lets go of
// the one read least recently.
type Cache struct {
	mu    sync.Mutex
	files map[string]*entry
	max   int
	tick  uint64
	store Store
	// shed is that the cache feeds its store alone and is never asked for a File
	shed bool
	// bytes is about what the parsers of a cache that sheds hold
	bytes int64
	// parsed is how many transcript bytes this cache has fed its parsers.
	parsed atomic.Int64
}

type entry struct {
	mu     sync.Mutex
	parser *Parser
	offset int64
	file   *File
	used   uint64
	noted  time.Time
	from   int64 // where the facts not yet noted start
	bytes  int64 // the entry's part of its cache's bytes, under the cache's mu
}

// MaxFiles is how many transcripts a cache holds: a month of a large
// fleet's sessions, past which the least recently read is let go.
const MaxFiles = 4096

// NewCache is an empty cache of at most MaxFiles.
func NewCache() *Cache { return NewCacheOf(MaxFiles) }

// NewCacheOf is an empty cache of at most n files.
func NewCacheOf(n int) *Cache { return &Cache{files: map[string]*entry{}, max: max(n, 1)} }

// WithStore is c resuming from s and noting in it what it reads.
func (c *Cache) WithStore(s Store) *Cache {
	c.store = s
	return c
}

// Feed is a cache that reads for its store s alone: of each transcript it keeps what it needs to read
// on, and nothing that s was given.
type Feed struct{ c *Cache }

// NewFeed is an empty Feed into s of at most MaxFiles.
func NewFeed(s Store) *Feed {
	c := NewCache().WithStore(s)
	c.shed = true
	return &Feed{c: c}
}

// Feed gives the store what the transcript at path gained.
func (f *Feed) Feed(path string) error {
	_, err := f.c.Read(path)
	return err
}

// Parsed is how many transcript bytes the feed has parsed.
func (f *Feed) Parsed() int64 { return f.c.Parsed() }

// Bytes is about how much memory what the feed keeps takes.
func (f *Feed) Bytes() int64 {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	return f.c.bytes
}

// At is where the feed would read the transcript at path on from, were it read anew from a checkpoint
// made now, and false where it keeps nothing of it.
func (f *Feed) At(path string) (int64, bool) {
	f.c.mu.Lock()
	e := f.c.files[path]
	f.c.mu.Unlock()
	if e == nil {
		return 0, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.parser == nil {
		return 0, false
	}
	return e.parser.resumeAt(), true
}

// Drop lets go of what the feed keeps of the transcript at path: given it again, it goes on from
// where its store holds it.
func (f *Feed) Drop(path string) {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	f.c.drop(path)
}

// Parsed is how many transcript bytes the cache has parsed.
func (c *Cache) Parsed() int64 { return c.parsed.Load() }

// Read is the transcript at path as far as it is written now.
//
// It opens the file first and reads its size and key from the open handle
// (the key through go-files' fileid, which needs the open file on
// Windows), so a Read that finds nothing new costs one open where a stat
// was.
func (c *Cache) Read(path string) (*File, error) {
	f, st, err := open(path)
	if err != nil {
		c.mu.Lock()
		c.drop(path)
		c.mu.Unlock()
		return nil, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	key, kerr := fileid.Of(f)
	c.mu.Lock()
	e := c.files[path]
	if e == nil {
		e = &entry{}
		c.files[path] = e
		c.evict()
	}
	c.tick++
	e.used = c.tick
	c.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	size := st.Size()
	if e.parser != nil && size < e.offset || e.parser != nil && c.refused(key, kerr, size) {
		e.parser = nil
	}
	if e.parser != nil && size == e.offset && (c.shed || e.file != nil) {
		if c.shed && e.from < e.parser.resumeAt() && time.Since(e.noted) >= NoteEvery {
			c.note(e, path, f, key, kerr, size) // what it gained within NoteEvery of its last note
		}
		return e.file, nil
	}
	if e.parser == nil {
		if err := c.start(e, path, f, key, kerr, size); err != nil {
			e.parser = nil
			return nil, err
		}
	}
	if size > e.offset {
		if _, err := f.Seek(e.offset, io.SeekStart); err != nil {
			return nil, err
		}
		if err := e.parser.Feed(io.LimitReader(f, size-e.offset)); err != nil {
			return nil, err
		}
		c.parsed.Add(size - e.offset)
		e.offset = size
		if c.store != nil && time.Since(e.noted) >= NoteEvery {
			c.note(e, path, f, key, kerr, size)
		}
	}
	if c.shed {
		e.parser.Shed()
		c.weigh(path, e)
		return nil, nil //nolint:nilnil // a Feed's: it has no File to give
	}
	e.file = e.parser.File()
	return e.file, nil
}

// open is the transcript at path, open, and its info from the handle.
func open(path string) (*os.File, os.FileInfo, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path its folder listing gave
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close() //nolint:errcheck // opened to read: the Stat error is the one returned
		return nil, nil, err
	}
	return f, st, nil
}

// refused is whether the store refused a note of the file key names, so
// what its parser read past the store's position was never written. A key
// that could not be read refuses nothing, as before.
func (c *Cache) refused(key fileid.ID, kerr error, size int64) bool {
	if c.store == nil || kerr != nil {
		return false
	}
	return c.store.Refused(fact.FileID{Dev: key.Dev, Ino: key.Ino, Size: size})
}

// start is e's parser: resumed where the store stopped reading the file,
// or new. A store whose read of the file failed is that error, never a new
// parser that reads the file again from 0. The caller holds e.mu.
func (c *Cache) start(e *entry, path string, f io.ReaderAt, key fileid.ID, kerr error, size int64) error {
	e.parser, e.offset, e.file, e.noted, e.from = NewParser(path), 0, nil, time.Time{}, 0
	if c.store == nil {
		return nil
	}
	defer func() { e.parser.Emit() }()
	if kerr != nil {
		return nil
	}
	id, err := fact.Identify(key.Dev, key.Ino, f, size)
	if err != nil {
		return nil
	}
	h, ok, err := c.store.Resume(context.Background(), id)
	if err != nil {
		return fmt.Errorf("the index: %w", err)
	}
	if !ok || h.Offset > size {
		return nil
	}
	// a parser that emitted no facts can't go on emitting them
	if p, err := Resume(f, path, h.State, h.Offset, h.Past); err == nil && p.Emitting() {
		e.parser, e.offset, e.from = p, h.Offset, h.Offset
	}
	return nil
}

// note hands the store what e's parser read since it was last noted. A
// state over the cap is noted as none, and the file is parsed from its
// start next time. The caller holds e.mu.
func (c *Cache) note(e *entry, path string, r io.ReaderAt, key fileid.ID, kerr error, size int64) {
	if kerr != nil {
		return
	}
	id, err := fact.Identify(key.Dev, key.Ino, r, size)
	if err != nil {
		return
	}
	state, at, err := e.parser.Checkpoint()
	switch {
	case errors.Is(err, fact.ErrState):
		state, at = nil, e.parser.resumeAt()
	case err != nil:
		return
	}
	c.store.Note(id, path, e.from, at, state, e.parser.Facts())
	e.from, e.noted = at, time.Now()
}

// weigh counts what e, the entry of path, holds now among c's bytes. The caller holds e.mu.
func (c *Cache) weigh(path string, e *entry) {
	n := e.parser.weight()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.files[path] == e { // else let go of while it was read
		c.bytes += n - e.bytes
		e.bytes = n
	}
}

// drop lets go of path's entry, if c has one. The caller holds c.mu.
func (c *Cache) drop(path string) {
	if e := c.files[path]; e != nil {
		c.bytes -= e.bytes
		delete(c.files, path)
	}
}

// evict lets go of the least recently read file while the cache holds
// more than max. The caller holds c.mu.
func (c *Cache) evict() {
	for len(c.files) > c.max {
		var oldest string
		var at uint64
		first := true
		for p, e := range c.files {
			if e.used != 0 && (first || e.used < at) {
				oldest, at, first = p, e.used, false
			}
		}
		if first {
			return
		}
		c.drop(oldest)
	}
}

// Forget drops every file not in keep, so a transcript Claude swept is not
// held for ever.
func (c *Cache) Forget(keep map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for p := range c.files {
		if !keep[p] {
			c.drop(p)
		}
	}
}

// Len is how many files the cache holds.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.files)
}
