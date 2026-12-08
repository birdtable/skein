package spool

// The spool's days as files: which day files a folder holds, and the
// whole lines of one read on from an offset.

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/lines"
)

// Days are the day files in dir, a project's spool folder, oldest first:
// each day's plain file, or its closed and compressed one where no plain
// one is left. No folder is none.
func Days(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		day := dayOf(n)
		if _, err := time.Parse(time.DateOnly, day); err != nil || day == n || e.IsDir() {
			continue
		}
		if strings.HasSuffix(n, ".gz") && slices.ContainsFunc(ents, func(o os.DirEntry) bool { return o.Name() == day+".jsonl" }) {
			continue // being closed: the plain file is the day still
		}
		out = append(out, filepath.Join(dir, n))
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(dayOf(a), dayOf(b)) })
	return out, nil
}

func dayOf(path string) string {
	return strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".gz"), ".jsonl")
}

// read hands line each whole line of br, which starts at offset from,
// trimmed and with blank ones left out, and is the offset past the last
// one: lines.From's rule. br's buffer is 2*MaxLine+1, so From reads
// through it, and a line past it is passed over.
func read(br *bufio.Reader, from int64, line func([]byte, int64)) (int64, error) {
	next, _, err := lines.From(br, from, 2*MaxLine, func(b []byte, off int64) {
		if t := bytes.TrimSpace(b); len(t) > 0 {
			line(t, off)
		}
	})
	return next, err
}
