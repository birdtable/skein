package orca

// What skein keeps of a terminal it made: the one thing that says a
// terminal is skein's.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-files/write"
)

// marks are what a terminal is known by. All of them agree or it is not
// skein's: Orca gives a handle once, an incarnation is one process of it,
// and a pid is another program's seconds after it ends.
type marks struct {
	Handle      string `json:"handle"`
	Incarnation string `json:"incarnationId"`
	PID         int    `json:"pid"`
	Started     string `json:"pidStarted"`
}

// whole is whether every mark was read.
func (m marks) whole() bool {
	return m.Handle != "" && m.Incarnation != "" && m.PID > 0 && m.Started != ""
}

// record is <state>/<project>/orca/<agent>.json.
type record struct {
	marks
	Dir string    `json:"dir"`
	At  time.Time `json:"at"`
}

var safeLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// folder is project's records, as a folder only this account reaches: 0700,
// or on Windows its access list, where a mode says nothing.
func (l *Launcher) folder(project string) (string, error) {
	switch {
	case l.Records == "":
		return "", errors.New("the orca launcher has no state folder to keep its terminals in")
	case !safeLabel.MatchString(project):
		return "", fmt.Errorf("%q is not a project name", project)
	}
	return filepath.Join(l.Records, project, program), nil
}

// private is folder, made private where it is not there.
func (l *Launcher) private(project string) (*os.Root, string, error) {
	d, err := l.folder(project)
	if err != nil {
		return nil, "", err
	}
	root, err := trust.MkdirPrivate(d, trust.Who{})
	return root, d, err
}

// put writes agent's record.
func (l *Launcher) put(project, agent string, r record) (err error) {
	root, _, err := l.private(project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return write.FileIn(root, agent+".json", append(b, '\n'), write.Mode(0o600))
}

// get is agent's record, and false where there is none.
func (l *Launcher) get(project, agent string) (record, bool, error) {
	d, err := l.folder(project)
	if err != nil {
		return record{}, false, err
	}
	if !safeLabel.MatchString(agent) {
		return record{}, false, fmt.Errorf("%q is not an agent name", agent)
	}
	b, err := os.ReadFile(filepath.Join(d, agent+".json")) //nolint:gosec // skein's own state
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, false, nil
	}
	var r record
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err == nil && !r.whole() {
		err = errors.New("it lacks a mark")
	}
	if err != nil {
		return record{}, false, fmt.Errorf("%s's record of its Orca terminal: %w", agent, err)
	}
	return r, true, nil
}

// forget removes agent's record where it still names m, and nothing newer.
func (l *Launcher) forget(project, agent string, m marks) error {
	r, ok, err := l.get(project, agent)
	if err != nil || !ok || r.marks != m {
		return err
	}
	d, err := l.folder(project)
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(d, agent+".json"))
}

// all is every record of project, by agent, or of every project for "".
func (l *Launcher) all(project string) (map[string]map[string]record, error) {
	glob := filepath.Join(l.Records, "*", program, "*.json")
	if project != "" {
		d, err := l.folder(project)
		if err != nil {
			return nil, err
		}
		glob = filepath.Join(d, "*.json")
	}
	files, err := filepath.Glob(glob)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]record{}
	for _, f := range files {
		p, agent := filepath.Base(filepath.Dir(filepath.Dir(f))), strings.TrimSuffix(filepath.Base(f), ".json")
		r, ok, err := l.get(p, agent)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if out[p] == nil {
			out[p] = map[string]record{}
		}
		out[p][agent] = r
	}
	return out, nil
}

// sorted is m's keys in order.
func sorted[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
