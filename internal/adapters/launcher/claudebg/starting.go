package claudebg

// A start in hand: what skein writes down before claude runs, so a session
// claude made and did not name is found again, and is never a person's.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
)

// startingSuffix ends the file of an agent's start in hand, beside its
// record and never read as one: records reads .json alone.
const startingSuffix = ".starting"

// A starting is one start of an agent whose session is not recorded yet.
type starting struct {
	// Resume is the session id a resume continues, "" for a new session,
	// and Name and Dir are what a new one is called and runs in.
	Resume string    `json:"resume,omitempty"`
	Name   string    `json:"name,omitempty"`
	Dir    string    `json:"dir"`
	At     time.Time `json:"at"`
	// Before are the background sessions that ran before it: none is its.
	Before []string `json:"before,omitempty"`
}

func (l *Launcher) startingPath(project, agent string) (string, error) {
	p, err := l.recordPath(project, agent)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(p, ".json") + startingSuffix, nil
}

// begin writes down the start of argv in dir, with the sessions that run
// now. Where claude's list cannot be read nothing is to start: the session
// could not be told from a person's.
func (l *Launcher) begin(ctx context.Context, path string, argv []string, dir string) (starting, error) {
	ss, err := l.sessions(ctx)
	if err != nil {
		return starting{}, fmt.Errorf("nothing was started, since claude's sessions could not be read first: %w", err)
	}
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return starting{}, err
		}
	}
	p := starting{Resume: flagValue(argv, "--resume"), Name: flagValue(argv, "--name"), Dir: dir, At: time.Now().UTC()}
	for key := range live(ss) {
		p.Before = append(p.Before, key)
	}
	slices.Sort(p.Before)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return starting{}, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return starting{}, err
	}
	return p, write.File(path, append(b, '\n'), write.Mode(0o600))
}

// inHand is the start path holds, and false where there is none.
func inHand(path string) (starting, bool, error) {
	var p starting
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state
	if errors.Is(err, os.ErrNotExist) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, false, fmt.Errorf("%s: %w", path, err)
	}
	return p, true, nil
}

// errNoSession is a list that holds no session a start could have made, and
// errUnsure one that holds a session it may have made and skein cannot say.
var (
	errNoSession = errors.New("claude's list holds no such session")
	errUnsure    = errors.New("skein cannot tell which session is the agent's, and takes none of them")
)

// made is the session p's start made: the live one that did not run before
// it, under the session id it resumes, or under its name, in its folder,
// begun while the start could still run. More than one, or one of a start
// with no name to know it by, is errUnsure: any of them may be a person's
// (R2).
func (p starting) made(ss []session) (session, error) {
	var found []session
	for key, s := range live(ss) {
		if slices.Contains(p.Before, key) {
			continue
		}
		mine := s.SessionID == p.Resume
		if p.Resume == "" {
			mine = (p.Name == "" || s.Name == p.Name) && sameFolder(s.Cwd, p.Dir) &&
				s.StartedAt >= p.At.UnixMilli() && s.StartedAt <= p.At.Add(ExecTimeout).UnixMilli()
		}
		if mine {
			found = append(found, s)
		}
	}
	switch {
	case len(found) == 0:
		return session{}, errNoSession
	case len(found) == 1 && (p.Resume != "" || p.Name != ""):
		return found[0], nil
	}
	keys := make([]string, 0, len(found))
	for _, s := range found {
		keys = append(keys, s.key())
	}
	slices.Sort(keys)
	return session{}, fmt.Errorf("%w: %s; look with claude agents, and end the one that is not wanted with claude stop <id>", errUnsure, strings.Join(keys, ", "))
}
