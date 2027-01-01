package unsent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The most events given to a put at once, and the most bytes of their files
// before one more is left for the next: what a request to the database can
// wait behind, and well under the most bytes of one message to it. An event
// larger than that goes alone. On a Mac with an M-series processor one event
// took 2 ms, 4 together 6 ms and 16 together 18 ms: past 4 a request waits
// longer for little saved.
const (
	mostTogether  = 4
	bytesTogether = 256 << 10
)

// Put writes events' rows, each with its content (Content), in their order.
// It answers how many of them, from the first, are written, and why the next
// is not: spec.ErrRefusedRow where the record refuses it, or one written
// together with it, for good.
type Put func([]spec.EventPut) (int, error)

// kept is one unsent event read from its file.
type kept struct {
	path string
	file []byte
	put  spec.EventPut
}

// TakeIn gives put project's unsent events, those of a session in the order
// they happened, several at a time, and removes the files of the ones it
// writes. An event it refuses for good is kept and not given again, one whose
// data is past MaxContent too, and holds back none of the others; any other
// failure leaves the rest for the next call. It returns what could not be
// taken in, and is one read of a folder where nothing is unsent.
func TakeIn(state, project string, put Put) error {
	if !paths.IsName(project) {
		return nil
	}
	dir := filepath.Join(state, project, folder)
	names, err := held(dir)
	if err != nil {
		return err
	}
	var errs []error
	var some []kept
	size := 0
	flush := func() (goOn bool) {
		goOn, err := giveAll(some, put)
		errs = append(errs, err)
		some, size = nil, 0
		return goOn
	}
	for _, n := range names {
		if !strings.HasSuffix(n, ending) {
			continue
		}
		k, err := read(filepath.Join(dir, n), project)
		if errors.Is(err, fs.ErrNotExist) {
			continue // its send was answered meanwhile
		}
		if errors.Is(err, spec.ErrRefusedRow) {
			errs = append(errs, k.setAside(err))
			continue
		}
		if err != nil {
			errs = append(errs, err)
			break
		}
		if len(some) == mostTogether || len(some) > 0 && size+len(k.file) > bytesTogether {
			if !flush() {
				return errors.Join(errs...) // this project's database takes none just now
			}
		}
		some, size = append(some, k), size+len(k.file)
	}
	flush()
	return errors.Join(errs...)
}

// giveAll gives some to put together, and where one is refused, each one not
// written yet alone, so that the refused one alone is set aside. It is false
// where the database takes none just now.
func giveAll(some []kept, put Put) (goOn bool, err error) {
	written, err := give(some, put)
	if !errors.Is(err, spec.ErrRefusedRow) {
		return err == nil, err
	}
	left := some[written:]
	if len(left) == 1 {
		return true, left[0].setAside(err)
	}
	var refusals []error
	for i, k := range left {
		_, err := give(left[i:i+1], put)
		switch {
		case errors.Is(err, spec.ErrRefusedRow):
			refusals = append(refusals, k.setAside(err))
		case err != nil:
			return false, errors.Join(append(refusals, err)...)
		}
	}
	return true, errors.Join(refusals...)
}

// give gives some to put and removes the files of the ones it wrote, which it
// counts.
func give(some []kept, put Put) (int, error) {
	if len(some) == 0 {
		return 0, nil
	}
	puts := make([]spec.EventPut, 0, len(some))
	for _, k := range some {
		puts = append(puts, k.put)
	}
	n, err := put(puts)
	for _, k := range some[:n] {
		if rerr := os.Remove(k.path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return n, errors.Join(err, rerr)
		}
	}
	return n, err
}

// read is the unsent event in the file at path: spec.ErrRefusedRow for one
// that is no event of project, or whose data no row can name.
func read(path, project string) (kept, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a name read from skein's own folder
	if err != nil {
		return kept{}, err
	}
	k := kept{path: path, file: b}
	var e spec.SpoolEvent
	if err := json.Unmarshal(b, &e); err != nil || e.Project != project {
		return k, errors.Join(spec.ErrRefusedRow, err)
	}
	k.put.Event, k.put.Payload, err = Content(e)
	if err != nil {
		return k, errors.Join(spec.ErrRefusedRow, err)
	}
	return k, nil
}

// setAside keeps k's file as refused, and is why beside what went wrong.
func (k kept) setAside(why error) error {
	err := write.File(strings.TrimSuffix(k.path, ending)+refused, k.file, write.Mode(0o600), write.NoSync())
	if err == nil {
		err = os.Remove(k.path)
	}
	return errors.Join(why, err)
}
