// Package unsent keeps each event whose row was not written, one file under
// the project's folder in skein's state, its data whole. A hook writes the
// file only when its send fails or is skipped; another writer may hold it
// from before its send until the row is written. skein-engine takes the
// files in. While a session has one, its rows are behind what happened.
package unsent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A file's name is its session, a comma and the event's id, both escaped, so
// neither holds a comma. A file the record refused is kept under refused.
const (
	folder  = "unsent"
	ending  = ".json"
	refused = ".refused"
)

// Hold writes e's file under skein's state folder state, and returns what
// removes it, for once e's row is written. An event of no project has no
// rows, and no file.
func Hold(state string, e spec.SpoolEvent) (sent func(), err error) {
	return hold(state, e, e.ID)
}

// HoldTurnEnd keeps the end of a turn in the one file its session has for it,
// written over by the next, so the turns that end with no Engine make no pile.
// The event keeps its own id.
func HoldTurnEnd(state string, e spec.SpoolEvent) error {
	_, err := hold(state, e, "turn-end")
	return err
}

// hold is Hold in the file named for e's session and name.
func hold(state string, e spec.SpoolEvent, name string) (sent func(), err error) {
	if e.Project == "" {
		return func() {}, nil
	}
	if state == "" || !paths.IsName(e.Project) {
		return func() {}, errors.New("an unsent event has nowhere to be kept")
	}
	dir := filepath.Join(state, e.Project, folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}, err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return func() {}, err
	}
	path := filepath.Join(dir, url.QueryEscape(e.Session)+","+url.QueryEscape(name)+ending)
	if err := write.File(path, b, write.Mode(0o600), write.NoSync()); err != nil {
		return func() {}, err
	}
	return func() { _ = os.Remove(path) }, nil //nolint:errcheck // one left behind is sent again, which changes nothing
}

// Folders is where unsent events are kept under state, for a caller that
// watches for one: each of projects', made where it is not there, and any
// other project's that is. The error is what could not be read or made,
// beside the folders that could.
func Folders(state string, projects []string) ([]string, error) {
	var out []string
	var errs []error
	for _, p := range projects {
		if !paths.IsName(p) {
			continue
		}
		dir := filepath.Join(state, p, folder)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, dir)
	}
	all, err := os.ReadDir(state)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, p := range all {
		dir := filepath.Join(state, p.Name(), folder)
		if !paths.IsName(p.Name()) || slices.Contains(out, dir) {
			continue
		}
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			out = append(out, dir)
		}
	}
	return out, errors.Join(errs...)
}

// Sessions is each session of project that has an event with no row. An
// error is a folder that can't be read, so no session's rows are known to be
// whole.
func Sessions(state, project string) (map[string]bool, error) {
	names, err := held(filepath.Join(state, project, folder))
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, n := range names {
		escaped, _, ok := strings.Cut(n, ",")
		if !ok {
			continue
		}
		if s, err := url.QueryUnescape(escaped); err == nil {
			out[s] = true
		}
	}
	return out, nil
}

// held is the names of the events' files in dir, none where it is not there.
// A file where the folder goes is an error: Windows reports listing one as
// not there.
func held(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) && !isFile(dir) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range entries {
		n := f.Name() // a write's own temporary file starts with a dot
		if !strings.HasPrefix(n, ".") && (strings.HasSuffix(n, ending) || strings.HasSuffix(n, refused)) {
			out = append(out, n)
		}
	}
	return out, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Projects is the projects under state that may have unsent events.
func Projects(state string) ([]string, error) {
	all, err := os.ReadDir(state)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range all {
		if p.IsDir() && paths.IsName(p.Name()) {
			out = append(out, p.Name())
		}
	}
	return out, nil
}

// Waiting is how many events under state wait to be taken in, and when the
// oldest was kept (its file's time), the zero time with none. A folder that
// can't be read is an error: how many wait is then unread, never 0. A
// refused event is kept aside, not waiting.
func Waiting(state string) (n int, oldest time.Time, err error) {
	projects, err := os.ReadDir(state)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, time.Time{}, nil
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	var errs []error
	for _, p := range projects {
		if !p.IsDir() || !paths.IsName(p.Name()) {
			continue
		}
		dir := filepath.Join(state, p.Name(), folder)
		names, herr := held(dir)
		if herr != nil {
			errs = append(errs, herr)
			continue
		}
		for _, name := range names {
			if !strings.HasSuffix(name, ending) {
				continue
			}
			info, ierr := os.Stat(filepath.Join(dir, name))
			if ierr != nil {
				continue // taken in meanwhile
			}
			n++
			if oldest.IsZero() || info.ModTime().Before(oldest) {
				oldest = info.ModTime()
			}
		}
	}
	return n, oldest, errors.Join(errs...)
}
