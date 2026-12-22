// Package edit is the one editor of a roster's files: a setting in a kind's
// kinds/<kind>.toml or an agent's agents/<name>.toml (SetKey), and
// skein.toml's agent lines, teams and top-level keys (edit.go). It changes
// the one thing it is asked to and keeps every other byte, comments and
// order included.
package edit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/facts/roster/read"
	tomledit "github.com/npikall/toml-edit"
)

// A Check is why value is not right for key in the file it goes to, ""
// when it is: the key table's own words, the ones check prints, which the
// caller hands in.
type Check func(key string, value any) string

// A Refused is a value the key table refused, with the table's reason.
type Refused struct {
	Key    string
	Reason string
}

func (r *Refused) Error() string { return r.Key + ": " + r.Reason }

// A Change is one setting's file before and after: Before is nil for a
// file SetKey makes.
type Change struct {
	Path          string
	Before, After []byte
}

// Plan is the change SetKey would make, writing nothing: key set to value
// in level's file for name, under the roster's folder. A key the file
// holds keeps its line, its spacing and its comment, and only its value
// changes; a key it does not hold is added after its last top-level key.
// A value check refuses is a *Refused.
func Plan(roster, level, name, key string, value any, check Check) (Change, error) {
	if why := check(key, value); why != "" {
		return Change{}, &Refused{Key: key, Reason: why}
	}
	path, err := fileOf(roster, level, name)
	if err != nil {
		return Change{}, err
	}
	c := Change{Path: path}
	before, err := os.ReadFile(path) //nolint:gosec // the roster's own file, named by level and name
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return Change{}, err
	default:
		c.Before = before
	}
	d, err := tomledit.Parse(string(c.Before))
	if err != nil {
		return Change{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, ok := d.Get(key); ok {
		err = d.Set([]string{key}, value)
	} else {
		err = d.Insert([]string{key}, value)
	}
	if err != nil {
		return Change{}, fmt.Errorf("%s: %w", path, err)
	}
	c.After = []byte(d.String())
	return c, nil
}

// SetKey makes the change Plan says and writes it, keeping the file's
// mode; a file that is not there is made.
func SetKey(roster, level, name, key string, value any, check Check) (Change, error) {
	c, err := Plan(roster, level, name, key, value, check)
	if err != nil {
		return Change{}, err
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o750); err != nil {
		return Change{}, err
	}
	if err := write.File(c.Path, c.After, write.KeepMode()); err != nil {
		return Change{}, err
	}
	return c, nil
}

// fileOf is level's file for name beside the roster: kinds/<name>.toml or
// agents/<name>.toml. The name is one folder entry; whether it is a good
// kind's or agent's name is check's to say.
func fileOf(roster, level, name string) (string, error) {
	var dir string
	switch level {
	case read.Kind:
		dir = "kinds"
	case read.Agent:
		dir = "agents"
	default:
		return "", fmt.Errorf("%q has no file of its own to set a key in: a kind's or an agent's has", level)
	}
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return "", fmt.Errorf("%q is not a %s's name", name, level)
	}
	return filepath.Join(filepath.Dir(roster), dir, name+".toml"), nil
}
