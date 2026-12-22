package claudebg

// skein's own record of each background session it started: claude keeps no
// label on a session, so the record is the label List reads (R2).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
)

// recordsFolder is the folder of a project's records, in its folder of
// skein's state: <Records>/<project>/claudebg/<agent>.json.
const recordsFolder = "claudebg"

// A record is one session skein started: who it is for, claude's short id
// for it and, where the list gave it, its session id.
type record struct {
	Launcher  string    `json:"launcher"`
	Project   string    `json:"project"`
	Agent     string    `json:"agent"`
	ID        string    `json:"id"`
	SessionID string    `json:"session_id,omitempty"`
	Name      string    `json:"name,omitempty"`
	Dir       string    `json:"dir,omitempty"`
	At        time.Time `json:"at"`
	// Closed is when skein closed it. A closed session a person resumes by
	// hand is theirs, so a closed record names no session.
	Closed *time.Time `json:"closed,omitempty"`
}

// ErrNoRecords is a launcher given no state folder: it can keep no record,
// so it cannot say which sessions are skein's.
var ErrNoRecords = errors.New("the claude launcher has no state folder to keep its sessions in")

// safeLabel is a project's or an agent's name as a folder or a file takes it.
var safeLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// safeKey is a session id as a command line takes it: never an option.
var safeKey = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]*$`)

func (l *Launcher) recordPath(project, agent string) (string, error) {
	switch {
	case l.Records == "":
		return "", ErrNoRecords
	case !safeLabel.MatchString(project):
		return "", fmt.Errorf("%q is not a project name", project)
	case !safeLabel.MatchString(agent):
		return "", fmt.Errorf("%q is not an agent name", agent)
	}
	return filepath.Join(l.Records, project, recordsFolder, agent+".json"), nil
}

// writeRecord keeps r, over the record its agent had.
func (l *Launcher) writeRecord(r record) error {
	p, err := l.recordPath(r.Project, r.Agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return write.File(p, append(b, '\n'), write.Mode(0o600))
}

// records are the records of project, "" every project's, sorted by
// project and agent. One that does not read fails them all: a record left
// out would make skein's own session read as a person's.
func (l *Launcher) records(project string) ([]record, error) {
	if l.Records == "" {
		return nil, ErrNoRecords
	}
	in := project
	if in == "" {
		in = "*"
	} else if !safeLabel.MatchString(project) {
		return nil, fmt.Errorf("%q is not a project name", project)
	}
	names, err := filepath.Glob(filepath.Join(l.Records, in, recordsFolder, "*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []record
	for _, n := range names {
		b, err := os.ReadFile(n) //nolint:gosec // skein's own state
		if err != nil {
			return nil, err
		}
		var r record
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		// the path is the label: a record copied into another project's
		// folder is that project's
		r.Project = filepath.Base(filepath.Dir(filepath.Dir(n)))
		r.Agent = strings.TrimSuffix(filepath.Base(n), ".json")
		out = append(out, r)
	}
	return out, nil
}

// open are the records in rs that name a session: the ones not closed.
func open(rs []record) []record {
	return slices.DeleteFunc(slices.Clone(rs), func(r record) bool { return r.Closed != nil || r.ID == "" })
}

// recordOf is the record that names the session h does, closed or not.
func (l *Launcher) recordOf(key string) (record, bool, error) {
	rs, err := l.records("")
	if err != nil {
		return record{}, false, err
	}
	for _, r := range rs {
		if r.ID == key {
			return r, true, nil
		}
	}
	return record{}, false, nil
}

// markClosed marks the record that names key closed, so no listing holds
// it again. No such record is nothing to mark.
func (l *Launcher) markClosed(key string) error {
	if l.Records == "" {
		return nil
	}
	r, ok, err := l.recordOf(key)
	if err != nil || !ok || r.Closed != nil {
		return err
	}
	now := time.Now().UTC()
	r.Closed = &now
	return l.writeRecord(r)
}
