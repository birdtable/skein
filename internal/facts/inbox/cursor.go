package inbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// The delivery cursor has two marks, both a count of inbox lines. TakeTo
// moves the taken mark once the agent has read a note (the acknowledgement);
// Handed moves the handed mark before the wake that carries it is written.
// A note past taken and up to handed was given out and never confirmed: a
// crash between the two. It is delivered again, marked redelivered, and
// never lost, since the taken mark, the one that hides a note, only moves
// after the delivery.
const handedSuffix = ".handed"

// readMark is the line count in a mark file, 0 for none or one unreadable.
func readMark(path string) int {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// Handed records that the notes up to mark, from Held, are about to be
// delivered. Call it before the wake is written and TakeTo after. A mark
// below the one recorded changes nothing.
func Handed(d paths.Dirs, project, agent string, mark int) error {
	s := store()
	return s.Handed(d, project, agent, mark)
}

// Handed is Store's: the handed mark beside the inbox file moved up.
func (File) Handed(d paths.Dirs, project, agent string, mark int) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	return moveMark(path, handedSuffix, mark)
}

// moveMark raises the mark at the inbox path plus suffix to mark, never
// lowers it, under the marks' own lock, <inbox>.lock: a lock of its own, so
// a mark never waits on an append, which holds the inbox. No inbox
// is no mark to move.
func moveMark(path, suffix string, mark int) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l, err := lock.Wait(context.Background(), path+".lock", "")
	if err != nil {
		return err
	}
	defer l.Release() //nolint:errcheck // the write's error is the one returned
	if mark <= readMark(path+suffix) {
		return nil
	}
	return write.File(path+suffix, []byte(strconv.Itoa(mark)+"\n"), write.Mode(0o600))
}
