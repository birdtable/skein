package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// instanceName is a throwaway's name: <kind>-<4 hex>.
var instanceName = regexp.MustCompile(`^([a-z][a-z0-9-]*)-([0-9a-f]{4})$`)

// An instance is what run keeps of a throwaway, for the share it counts
// against: its parent's team.
type instance struct {
	Kind   string    `json:"kind"`
	Parent string    `json:"parent"`
	Team   string    `json:"team,omitempty"`
	Task   string    `json:"task,omitempty"`
	At     time.Time `json:"at"`
}

func instancePath(d paths.Dirs, project, name string) (string, error) {
	p, err := d.Binding(project, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(p))), "instances", name+".json"), nil
}

func readInstance(d paths.Dirs, project, name string) (instance, bool) {
	p, err := instancePath(d, project, name)
	if err != nil {
		return instance{}, false
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state
	if err != nil {
		return instance{}, false
	}
	var in instance
	return in, json.Unmarshal(b, &in) == nil
}

// launched is what a start keeps of the session it minted.
type launched struct {
	Session string    `json:"session"`
	At      time.Time `json:"at"`
}

func agentState(d paths.Dirs, project, agent string) (string, error) {
	p, err := d.Binding(project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Dir(p), nil
}

func readLaunched(dirs paths.Dirs, project, agent string) (string, error) {
	d, err := agentState(dirs, project, agent)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(d, "launch.json")) //nolint:gosec // skein's own state
	if err != nil {
		return "", err
	}
	var l launched
	if err := json.Unmarshal(b, &l); err != nil {
		return "", err
	}
	return l.Session, nil
}

func writeLaunched(dirs paths.Dirs, project, agent, session string) error {
	d, err := agentState(dirs, project, agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(launched{Session: session, At: time.Now().UTC()})
	return write.File(filepath.Join(d, "launch.json"), append(b, '\n'), write.Mode(0o600))
}
