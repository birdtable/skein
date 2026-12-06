package configrecord

// The started file: one line per start, appended, in the agent's config
// folder (config.Dir). A start appends its record; a reader takes every line,
// the last being the start now.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	fwrite "github.com/birdtable/go-files/write"
)

// File is the started file's name in an agent's config folder.
const File = "started"

// maxRead is the most of one started file read: a start a minute for a year
// is well under it.
const maxRead = 64 << 20

// ErrNone is a config folder no start has written to.
var ErrNone = errors.New("no start recorded")

// Append adds r to the started file in dir as one line, by go-files'
// write.Append: held across processes, a torn last line ended
// first, a link at the name refused, and never moved aside.
func Append(dir string, r Record) error {
	b, err := r.line()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a root opened to append through
	ctx, cancel := context.WithTimeout(context.Background(), appendWait)
	defer cancel()
	return fwrite.Append(ctx, root, File, b, 0, fwrite.Unbounded())
}

// appendWait is how long Append waits for another start's append to the
// same file before its line is dropped and the error returned.
const appendWait = 2 * time.Second

// Read is every start the started file in dir records, oldest first.
// A line that is neither a record nor a bare hash is an error naming it.
func Read(dir string) ([]Record, error) {
	f, err := os.Open(filepath.Join(dir, File)) //nolint:gosec // skein's own state folder
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []Record
	sc := bufio.NewScanner(io.LimitReader(f, maxRead))
	sc.Buffer(make([]byte, 0, 4<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		r, err := parse(sc.Text())
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", File, n, err)
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNone
	}
	return out, nil
}

// Last is the start the started file in dir records last: the start now.
func Last(dir string) (Record, error) {
	all, err := Read(dir)
	if err != nil {
		return Record{}, err
	}
	return all[len(all)-1], nil
}
