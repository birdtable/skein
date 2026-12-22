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
	// Pending is the start file of a start whose terminal is not known yet,
	// written before Orca is asked for one and gone once the terminal's
	// marks are recorded or nothing surely runs. While it stands the agent
	// may be running, and no start goes over it.
	Pending string    `json:"pending,omitempty"`
	Tab     string    `json:"tab,omitempty"` // its pane key, tabs.go
	Dir     string    `json:"dir"`
	At      time.Time `json:"at"`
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
	p, err := l.file(project, agent)
	if err != nil {
		return record{}, false, err
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, false, nil
	}
	var r record
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err == nil && r.Pending == "" && !r.whole() {
		err = errors.New("it lacks a mark")
	}
	if err != nil {
		return record{}, false, fmt.Errorf("%s's record of its Orca terminal: %w", agent, err)
	}
	return r, true, nil
}

// forget removes agent's record where it still names m, and nothing newer.
func (l *Launcher) forget(project, agent string, m marks) error {
	return l.remove(project, agent, func(r record) bool { return r.Pending == "" && r.marks == m })
}

// settle removes agent's record where it is still f's pending one: nothing
// runs of that start.
func (l *Launcher) settle(project, agent string, f startFile) error {
	return l.remove(project, agent, func(r record) bool { return r.Pending == f.path })
}

func (l *Launcher) remove(project, agent string, which func(record) bool) error {
	r, ok, err := l.get(project, agent)
	if err != nil || !ok || !which(r) {
		return err
	}
	p, err := l.file(project, agent)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// file is where agent's record is.
func (l *Launcher) file(project, agent string) (string, error) {
	d, err := l.folder(project)
	if err != nil {
		return "", err
	}
	if !safeLabel.MatchString(agent) {
		return "", fmt.Errorf("%q is not an agent name", agent)
	}
	return filepath.Join(d, agent+".json"), nil
}

// all is every record of a terminal of project, by agent, or of every project
// for "". A pending one names no terminal, so it is left out.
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
		if !ok || r.Pending != "" {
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
