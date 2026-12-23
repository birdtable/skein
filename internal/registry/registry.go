// Package registry is the list of projects on this machine: the rows of
// the machine's database, which the Engine keeps, each a name and its file.
// It opens no roster: app/projectscope does, and picks the project a command
// means. Reading is here; Register (register.go) is the one writer, which
// setup, up and start call but in a dry run.
package registry

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is one project the machine knows.
type Entry struct {
	Name       string
	File       string
	Registered time.Time
}

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// rowsWait is how long a read or a write of the registry waits for the
// Engine, which keeps it.
const rowsWait = 10 * time.Second

// rowsOf is the registry's rows under the state folder state, the Engine's
// machine database as the build wired it.
func rowsOf(state string) (spec.ProjectRows, error) {
	if state == "" {
		return nil, errNoState
	}
	return spec.WiredProjectRows(state)
}

// rootCtx is the context of a call its caller handed none: the registry's
// readers and writers take only the folders, and bound their own wait.
var rootCtx = context.Background() //nolint:gochecknoglobals,forbidigo // read only

// bounded is rootCtx for wait.
func bounded(wait time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(rootCtx, wait)
}

// Read is every entry, by name. Where no Engine ever ran, nothing has
// registered a project: none, not an error. Where one ran and does not
// answer, the registry is unread, and so is the error (R5).
func Read(d paths.Dirs) ([]Entry, error) {
	rows, err := rowsOf(d.State)
	if err != nil {
		return nil, err
	}
	ctx, cancel := bounded(rowsWait)
	defer cancel()
	got, err := rows.Projects(ctx)
	if err != nil {
		return nil, fmt.Errorf("the list of fleets under %s is not read: %w", d.State, err)
	}
	out := make([]Entry, 0, len(got))
	for _, e := range got {
		out = append(out, Entry{Name: e.Name, File: e.File, Registered: e.Registered})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Lookup is the entry called name.
func Lookup(d paths.Dirs, name string) (Entry, bool, error) {
	entries, err := Read(d)
	if err != nil {
		return Entry{}, false, err
	}
	for _, e := range entries {
		if e.Name == name {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

// Find is the entry named name among entries, which one Read gave.
func Find(entries []Entry, name string) (Entry, bool) {
	for _, e := range entries {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}
