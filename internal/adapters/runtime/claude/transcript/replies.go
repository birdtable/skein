package transcript

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ReadReplies reads the transcript at path from its end back, TailChunk at
// a time and no further than MaxTail, for the context each main-thread
// reply held, newest first, until stop says enough of one (that one is
// kept). Lines are read as ReadTail reads them: a last line still being
// written is not read, and a sidechain's reply is not the session's.
func ReadReplies(path string, stop func(spec.TranscriptReading) bool) ([]spec.TranscriptReading, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path its folder listing gave
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return repliesFrom(f, st.Size(), stop, TailChunk)
}

// repliesFrom is ReadReplies over the size bytes of f.
func repliesFrom(f io.ReaderAt, size int64, stop func(spec.TranscriptReading) bool, chunk int64) ([]spec.TranscriptReading, error) {
	var out []spec.TranscriptReading
	r := newBack(f, size, chunk, MaxTail)
	for {
		l, ok, err := r.prev()
		if err != nil || !ok {
			return out, err
		}
		if rd, ok := readingOf(l); ok {
			out = append(out, rd)
			if stop(rd) {
				return out, nil
			}
		}
	}
}

// readingOf is the context a main-thread reply's line held, false for any
// other line.
func readingOf(b []byte) (spec.TranscriptReading, bool) {
	var l line
	if json.Unmarshal(bytes.TrimSpace(b), &l) != nil || l.IsSidechain || l.Type != lineAssistant || l.Message == nil {
		return spec.TranscriptReading{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return spec.TranscriptReading{}, false
	}
	u, ok := replyOf(l.Message, at.UTC())
	if !ok {
		return spec.TranscriptReading{}, false
	}
	return spec.TranscriptReading{At: at.UTC(), Context: u.Input + u.CacheRead + u.CacheWrite}, true
}
