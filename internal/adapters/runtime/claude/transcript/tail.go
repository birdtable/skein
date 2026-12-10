package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/icza/backscanner"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TailChunk is how much of a transcript ReadTail reads at a time, from
// its end back, and MaxTail how far back it reads before it stops: a
// reply this far from the end is past what a tail read is for, and the
// caller parses the file (Done false).
const (
	TailChunk = 64 << 10
	MaxTail   = 16 << 20
)

// A Tail is what a transcript's last lines say, read from its end back.
type Tail = spec.TranscriptTail

// ReadTail reads the transcript at path from its end back, TailChunk at a
// time, until it has the last line's time and the last reply's context,
// and with mode the newest permission mode too. So learning the context a
// session holds now costs the last few lines, not its whole history: a
// 700 MB transcript was parsed from byte 0 on every status. Lines
// are read as the Parser reads them: a last line with no newline is still
// being written and is not read, and a line longer than MaxLine is skipped.
func ReadTail(path string, mode bool) (Tail, error) { return readTail(path, mode, TailChunk) }

func readTail(path string, mode bool, chunk int64) (Tail, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path its folder listing gave
	if err != nil {
		return Tail{}, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return Tail{}, err
	}
	return tailFrom(f, st.Size(), mode, chunk)
}

// tailFrom is ReadTail over the size bytes of f.
func tailFrom(f io.ReaderAt, size int64, mode bool, chunk int64) (Tail, error) {
	var t Tail
	r := newBack(f, size, chunk, MaxTail)
	for !tailFound(&t, mode) {
		l, ok, err := r.prev()
		t.Read = r.read.n
		if err != nil {
			return t, err
		}
		if !ok {
			t.Done = r.atStart
			return t, nil
		}
		tailTake(&t, l, mode)
	}
	t.Read, t.Done = r.read.n, true
	return t, nil
}

func tailFound(t *Tail, mode bool) bool {
	return !t.Last.IsZero() && t.HasContext && (!mode || t.Mode != "")
}

// take is one whole line, read as the Parser's line reads it: decoded the
// same way, so a line one tears the other tears.
func tailTake(t *Tail, b []byte, mode bool) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return
	}
	var l line
	if json.Unmarshal(b, &l) != nil {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return
	}
	if t.Last.IsZero() && at.After(t.Last) {
		// a time before year 1 is not after none, as the Parser has it
		t.Last = at.UTC()
	}
	if l.IsSidechain {
		return
	}
	if !t.HasContext && l.Type == lineAssistant && l.Message != nil {
		if u, ok := replyOf(l.Message, at.UTC()); ok {
			t.Context, t.HasContext = u.Input+u.CacheRead+u.CacheWrite, true
			t.Usage = spec.TranscriptUsage{Input: max(u.Input, 0), Output: max(u.Output, 0), CacheRead: max(u.CacheRead, 0), CacheWrite: max(u.CacheWrite, 0)}
			t.HasUsage = true
		}
	}
	if mode && t.Mode == "" && l.Type == lineUser && l.PermissionMode != "" {
		t.Mode = cut(l.PermissionMode, 64)
	}
}

// back hands out a file's whole lines from its end back, by the Parser's
// rule: backscanner reads them (the backward read is icza's, not
// go-files'), and this is the rule around it. The bytes after the last
// newline are a line still being written and are dropped; a line longer
// than MaxLine is skipped, where backscanner would stop at it; and no more
// is read once maxRead bytes are.
type back struct {
	read  *bounded
	s     *backscanner.Scanner
	chunk int
	// end is where the line backscanner reads next ends: just before its
	// newline.
	end int64
	// first is whether the next line is the one after the last newline.
	first bool
	// atStart is whether the file's first line was reached, as against the
	// bound.
	atStart bool
	// whole is where the file's whole lines end: just past the last
	// newline, once the line after it has been passed.
	whole int64
}

func newBack(f io.ReaderAt, size, chunk, maxRead int64) *back {
	b := &back{read: &bounded{r: f, max: maxRead}, chunk: int(chunk), end: size, first: true}
	b.scan(size)
	return b
}

// scan starts a backscanner at end: the line before end is the next.
func (b *back) scan(end int64) {
	b.end = end
	b.s = backscanner.NewOptions(b.read, int(end), &backscanner.Options{ChunkSize: b.chunk, MaxBufferSize: MaxLine})
}

// prev is the line before the last one handed out, and false at the
// file's start or at the bound.
func (b *back) prev() ([]byte, bool, error) {
	for {
		l, pos, err := b.s.LineBytes()
		switch {
		case err == nil:
			b.end = int64(pos) - 1
			if b.first {
				b.first, b.whole = false, int64(pos) // after the last newline: still being written, or nothing
				continue
			}
			if len(l)+1 > MaxLine {
				continue // the file's first line, past MaxLine
			}
			return l, true, nil
		case errors.Is(err, io.EOF):
			b.atStart = true
			return nil, false, nil
		case errors.Is(err, errBound):
			return nil, false, nil
		case errors.Is(err, backscanner.ErrLongLine):
			// the MaxLine bytes before end hold no newline: the line is
			// skipped, as the Parser skips it, from the newline before it
			nl, err := b.newlineBefore(b.end - MaxLine)
			if errors.Is(err, errBound) {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, err
			}
			if b.first {
				b.whole = nl + 1
			}
			if nl < 0 {
				b.atStart = true
				return nil, false, nil
			}
			b.first = false
			b.scan(nl)
		default:
			return nil, false, err
		}
	}
}

// newlineBefore is where the last newline before from is, -1 for none.
func (b *back) newlineBefore(from int64) (int64, error) {
	buf := make([]byte, b.chunk)
	for pos := from; pos > 0; {
		n := min(int64(b.chunk), pos)
		if _, err := b.read.ReadAt(buf[:n], pos-n); err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		pos -= n
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return pos + int64(i), nil
		}
	}
	return -1, nil
}

// errBound is a read past maxRead.
var errBound = errors.New("past the bound a tail reads")

// bounded is r, counting what is read from it, which refuses a read once
// max bytes are.
type bounded struct {
	r   io.ReaderAt
	max int64
	n   int64
}

// ReadAt reads r at off, and refuses with errBound once max bytes are read.
func (b *bounded) ReadAt(p []byte, off int64) (int, error) {
	if b.n >= b.max {
		return 0, errBound
	}
	n, err := b.r.ReadAt(p, off)
	b.n += int64(n)
	return n, err
}
