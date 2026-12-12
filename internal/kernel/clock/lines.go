package clock

import (
	"bytes"
	"io"
	"sync"
	"time"
)

// Stamped is a writer that puts Stamp's time and a space at the start of
// every line written through it, the time read as each line begins, so a
// log made of what a process prints can date a line. A line written in
// pieces is stamped once. It is safe for concurrent writers, as one stdout
// and stderr given the same writer are.
type Stamped struct {
	mu  sync.Mutex
	to  io.Writer
	now func() time.Time
	mid bool // the last byte written was not a newline: its line is stamped
}

// NewStamped is a Stamped writing to w, the time from now, time.Now where
// that is nil.
func NewStamped(w io.Writer, now func() time.Time) *Stamped {
	if now == nil {
		now = time.Now
	}
	return &Stamped{to: w, now: now}
}

// Write puts p to the writer behind, a stamp ahead of each line's first
// byte, and says len(p) when that took them all.
func (s *Stamped) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out bytes.Buffer
	for rest := p; len(rest) > 0; {
		if !s.mid {
			out.WriteString(Stamp(s.now()))
			out.WriteByte(' ')
			s.mid = true
		}
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			out.Write(rest)
			break
		}
		out.Write(rest[:i+1])
		s.mid = false
		rest = rest[i+1:]
	}
	if _, err := s.to.Write(out.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close closes the writer behind, where it closes.
func (s *Stamped) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.to.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
