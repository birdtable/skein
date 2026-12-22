package initfleet

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/formation"
)

// Maker is the app's new fleet: init's own plan and its one writer, shown as
// the steps the app lists and carried out only by Apply.
type Maker struct {
	// Home is what a leading ~ in a typed folder stands for.
	Home string
}

// Dir is the folder a new fleet starts in: the current one.
func (Maker) Dir() string {
	d, err := Dir(Options{})
	if err != nil {
		return "."
	}
	return d
}

// Teams are who each team holds, in the order --team numbers them.
func (Maker) Teams() []string {
	var out []string
	for _, t := range Teams() {
		out = append(out, t[1])
	}
	return out
}

// Plan is what Apply would write for the team (1-based index into Teams),
// each file under dir. A folder that is not there is refused: init makes none.
func (m Maker) Plan(dir string, team int) ([]string, error) {
	p, err := m.plan(dir, team)
	if err != nil {
		return nil, err
	}
	return []string{formation.FileName + "  " + p.What, p.Runlog + "  the run log"}, nil
}

func (m Maker) plan(dir string, team int) (Plan, error) {
	if rest, ok := strings.CutPrefix(filepath.ToSlash(dir), "~"); ok && m.Home != "" && (rest == "" || rest[0] == '/') {
		dir = filepath.Join(m.Home, rest)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Plan{}, &Failure{Kind: FailDir, Cause: err}
	}
	if there, err := starterfile.Exists(dir); err != nil {
		return Plan{}, &Failure{Kind: FailRead, Path: dir, Cause: err}
	} else if !there {
		return Plan{}, fmt.Errorf("there is no folder %s", dir)
	}
	return Make(Options{Dir: dir, Team: team, Pin: DefaultPin})
}

// Apply writes the plan, and nothing before it.
func (m Maker) Apply(_ context.Context, dir string, team int) error {
	p, err := m.plan(dir, team)
	if err != nil {
		return err
	}
	return p.Apply()
}
