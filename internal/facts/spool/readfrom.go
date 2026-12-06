package spool

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// A Line is one whole line of a day file: its bytes without the newline,
// and the byte offset it starts at, the (source, at_offset) an events row
// is keyed by.
type Line struct {
	Offset int64
	Raw    []byte
}

// Event is l as an event, or why it is none (Parse).
func (l Line) Event() (Event, error) { return Parse(l.Raw) }

// ErrPastEnd is an offset past the end of its day: the file is not the one
// the offset was read from.
var ErrPastEnd = errors.New("the offset is past the end of the day file")

// ReadFrom is the whole lines of the day file at path that begin at from
// or after, oldest first, and next, the offset to read from again: past
// the last whole line, so a read from next returns no line twice. A torn
// last line, one with no newline yet, is not returned, and next stays at
// its start, so the next read returns it whole. A line longer than the
// reader's buffer is passed over. A day closed into path.gz since is read
// on at the same offsets, which are those of the plain file. It is the one
// reader of a day from a cursor.
func ReadFrom(path string, from int64) (lines []Line, next int64, err error) {
	if from < 0 {
		return nil, from, fmt.Errorf("offset %d is before the start of the day", from)
	}
	src, closeFile, err := openDay(path)
	if err != nil {
		return nil, from, err
	}
	defer closeFile()
	if err := skip(src, from); errors.Is(err, io.EOF) {
		return nil, from, fmt.Errorf("%w: %d in %s", ErrPastEnd, from, path)
	} else if err != nil {
		return nil, from, err
	}
	br := bufio.NewReaderSize(src, 2*MaxLine+1)
	next, err = read(br, from, func(b []byte, off int64) {
		lines = append(lines, Line{Offset: off, Raw: append([]byte(nil), b...)})
	})
	return lines, next, err
}

// skip moves src past its first n bytes: a seek in a plain file, a read in
// a closed one. io.EOF is a day shorter than n.
func skip(src io.Reader, n int64) error {
	if f, ok := src.(*os.File); ok {
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if n > st.Size() {
			return io.EOF
		}
		_, err = f.Seek(n, io.SeekStart)
		return err
	}
	_, err := io.CopyN(io.Discard, src, n)
	return err
}

// openDay opens the day at path, or the same day closed into path.gz, as
// its plain bytes.
func openDay(path string) (io.Reader, func(), error) {
	f, err := os.Open(path) //nolint:gosec // skein's own state folder
	gz := strings.HasSuffix(path, ".gz")
	if errors.Is(err, fs.ErrNotExist) && !gz {
		f, err = os.Open(path + ".gz") //nolint:gosec // the same day, closed and compressed
		gz = true
	}
	if err != nil {
		return nil, nil, err
	}
	closeFile := func() { _ = f.Close() }
	if !gz {
		return f, closeFile, nil
	}
	r, err := gzip.NewReader(f)
	if err != nil {
		closeFile()
		return nil, nil, err
	}
	return r, closeFile, nil
}
