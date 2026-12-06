// Package lines reads whole lines from an offset, the one rule skein's
// append-only logs are read by (#3550, A-38): the spool's days, the
// ledger, and the watch's look at the ledger's tail. It is the standard
// library's bufio over a reader the caller places at the offset, often an
// io.SectionReader: go-files has no lines package.
package lines

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// From hands fn each whole line of r, which starts at offset from, with
// the line's own offset and without its newline. next is the offset past
// the last whole line, so a read from next returns no line twice: a torn
// last line, one with no newline yet, is not handed over, and next stays
// at its start, so the next read returns it whole. A line longer than
// maxLine bytes, its newline left out, is passed over and counted in
// skipped; maxLine is at least 15, bufio's least buffer less one. fn must not keep the slice.
func From(r io.Reader, from int64, maxLine int, fn func(line []byte, off int64)) (next int64, skipped int, err error) {
	br := bufio.NewReaderSize(r, maxLine+1)
	start, off, long := from, from, false
	for {
		b, err := br.ReadSlice('\n')
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			long = true
			off += int64(len(b))
			continue
		case errors.Is(err, io.EOF):
			return start, skipped, nil
		case err != nil:
			return start, skipped, err
		}
		if long {
			skipped++
		} else {
			fn(bytes.TrimSuffix(b, []byte("\n")), start)
		}
		off += int64(len(b))
		start, long = off, false
	}
}
