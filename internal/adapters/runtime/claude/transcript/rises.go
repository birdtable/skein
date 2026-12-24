package transcript

// The rise read's memo, which skein-engine's reader keeps between rounds:
// per transcript, by its device and inode, the replies its last read back
// reached and where the file's whole lines ended then, so a round reads
// only what the file gained. A rise's stops only move forward in time (the
// window's start moves on, a compaction stays where it was), so the memo
// read through the same stop reaches what a fresh read does, and it keeps
// no reply a fresh read would not reach.

import (
	"bytes"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxClimb is how far back a rise read goes for where a climb crossed its
// floor: far past MaxTail, since a climb that stood over its floor for more
// of the file than MaxTail holds must keep one crossing date as the file
// grows. A memo's reads go on from where it stopped, so only its first read
// of a file reads that far.
const maxClimb = 256 << 20

// maxRises is how many transcripts a memo holds, past which it lets go of
// the one read least recently.
const maxRises = 1024

// Rises is the rise read's memo, which a Reader keeps where it is given
// one. Its zero is an empty memo.
type Rises struct {
	mu    sync.Mutex
	files map[fileid.ID]*rise
	lasts map[fileid.ID]lastReply
	tick  uint64
	// read is how many transcript bytes its reads have read.
	read atomic.Int64
}

// rise is one transcript's memo: replies, newest first, as far back as its
// stop, and whole, where the file's whole lines ended when they were read,
// with the bytes just before it (end) and the digest of the file's head
// (fact.Identify's), for the stop at from and floor.
type rise struct {
	mu      sync.Mutex
	used    uint64
	held    bool
	whole   int64
	end     []byte
	head    [32]byte
	from    time.Time
	floor   int64
	replies []spec.TranscriptReading
}

// lastReply is contextIn's answer of a file, size bytes long and changed at
// mod as it was read.
type lastReply struct {
	size    int64
	mod     time.Time
	context int64
	at      time.Time
	ok      bool
}

// contextIn is contextIn of the transcript at path, or what m read of it
// last where the file has the same size and time: a round asks it of every
// agent, and most of a fleet's transcripts stand still. A file changed within
// fingerprint.Settle of the read is read again the next time.
func (m *Rises) contextIn(path string) (int64, time.Time, bool) {
	if m == nil {
		return contextIn(path)
	}
	f, st, err := open(path)
	if err != nil {
		return 0, time.Time{}, false
	}
	key, kerr := fileid.Of(f)
	_ = f.Close() //nolint:errcheck // opened to read: a failed close loses nothing
	if kerr != nil {
		return contextIn(path)
	}
	m.mu.Lock()
	was, held := m.lasts[key]
	m.mu.Unlock()
	if held && was.size == st.Size() && was.mod.Equal(st.ModTime()) {
		return was.context, was.at, was.ok
	}
	began := time.Now()
	now := lastReply{size: st.Size(), mod: st.ModTime()}
	now.context, now.at, now.ok = contextIn(path)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lasts == nil || len(m.lasts) >= maxRises {
		m.lasts = map[fileid.ID]lastReply{}
	}
	if st.ModTime().Before(began.Add(-fingerprint.Settle)) {
		m.lasts[key] = now
	} else {
		delete(m.lasts, key)
	}
	return now.context, now.at, now.ok
}

// endLen is how many bytes before where a memo's read stopped it keeps, to
// know the file there is the one it read.
const endLen = 64

// bytesRead is how many transcript bytes m's reads have read.
func (m *Rises) bytesRead() int64 { return m.read.Load() }

// held is how many transcripts m holds.
func (m *Rises) held() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.files)
}

// replies are the replies of the transcript at path, newest first, back to
// where riseStop(from, floor) says enough: read whole where m is nil, its
// key can't be read or m holds nothing it can go on from, and otherwise
// only what the file gained since m's last read of it.
func (m *Rises) replies(path string, from time.Time, floor int64) ([]spec.TranscriptReading, error) {
	f, st, err := open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	size := st.Size()
	key, kerr := fileid.Of(f)
	if m == nil || kerr != nil {
		rs, _, n, err := readRise(f, 0, size, riseStop(from, floor), nil)
		if m != nil {
			m.read.Add(n)
		}
		return rs, err
	}
	e := m.entry(key)
	e.mu.Lock()
	defer e.mu.Unlock()
	var memo []spec.TranscriptReading
	lo := int64(0)
	if e.holds(f, size, from, floor) {
		memo, lo = e.replies, e.whole
	}
	rs, whole, n, err := readRise(f, lo, size, riseStop(from, floor), memo)
	m.read.Add(n)
	if err != nil {
		e.held = false
		return nil, err
	}
	end, head, err := marks(f, whole)
	e.held, e.whole, e.end, e.head, e.from, e.floor, e.replies = err == nil, whole, end, head, from, floor, rs
	return rs, nil
}

// marks are what the memo knows f by at at: the endLen bytes before at,
// and the digest of f's head up to at.
func marks(f io.ReaderAt, at int64) (end []byte, head [32]byte, err error) {
	if end, err = endOf(f, at); err != nil {
		return nil, head, err
	}
	id, err := fact.Identify(0, 0, f, at)
	return end, id.HeadSum, err
}

// endOf is the endLen bytes of f before at, fewer near its start.
func endOf(f io.ReaderAt, at int64) ([]byte, error) {
	b := make([]byte, min(at, endLen))
	if _, err := f.ReadAt(b, at-int64(len(b))); err != nil {
		return nil, err
	}
	return b, nil
}

// holds is whether e can be gone on from for f, size bytes long now, at
// from and floor: the file has not shrunk, its head and the bytes before
// where e's read stopped are the ones it read, the floor is the same and
// from is no earlier, so e's stop is still a stop. A file written again in
// place differs at one or the other (a reply's line ends in the same bytes
// as the next one's, so the end alone does not tell), and is read whole.
func (e *rise) holds(f io.ReaderAt, size int64, from time.Time, floor int64) bool {
	if !e.held || size < e.whole || floor != e.floor || from.Before(e.from) {
		return false
	}
	end, head, err := marks(f, e.whole)
	return err == nil && bytes.Equal(end, e.end) && head == e.head
}

// readRise reads f's replies from size back to lo, then goes on through
// memo, the replies before lo, until stop says enough of one (that one is
// kept): the replies, where f's whole lines end, and how many bytes it
// read. A read that met maxClimb before lo does not go on through memo,
// since what lies between was not read.
func readRise(f io.ReaderAt, lo, size int64, stop func(spec.TranscriptReading) bool, memo []spec.TranscriptReading) (out []spec.TranscriptReading, whole, n int64, err error) {
	b := newBack(io.NewSectionReader(f, lo, size-lo), size-lo, TailChunk, maxClimb)
	defer func() { whole, n = lo+b.whole, b.read.n }()
	for {
		l, ok, err := b.prev()
		if err != nil {
			return nil, 0, 0, err
		}
		if !ok {
			break
		}
		if rd, ok := readingOf(l); ok {
			out = append(out, rd)
			if stop(rd) {
				return out, 0, 0, nil
			}
		}
	}
	if !b.atStart {
		return out, 0, 0, nil
	}
	for _, rd := range memo {
		out = append(out, rd)
		if stop(rd) {
			break
		}
	}
	return out, 0, 0, nil
}

// entry is key's memo, made where m holds none, letting go of the one read
// least recently past maxRises.
func (m *Rises) entry(key fileid.ID) *rise {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files == nil {
		m.files = map[fileid.ID]*rise{}
	}
	m.tick++
	e := m.files[key]
	if e == nil {
		e = &rise{}
		m.files[key] = e
		for len(m.files) > maxRises {
			var oldest fileid.ID
			var at uint64
			for k, o := range m.files {
				if o != e && (at == 0 || o.used < at) {
					oldest, at = k, o.used
				}
			}
			delete(m.files, oldest)
		}
	}
	e.used = m.tick
	return e
}
