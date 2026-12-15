package initfleet

import (
	"context"
	"path/filepath"
)

// Maker is the app's new fleet: init's own plan and its one writer, shown as
// the steps the app lists and carried out only by Apply.
type Maker struct{}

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

// Plan is what Apply would write for the team (1-based index into Teams).
func (m Maker) Plan(dir string, team int) ([]string, error) {
	p, err := Make(Options{Dir: dir, Team: team})
	if err != nil {
		return nil, err
	}
	return []string{"write " + p.Toml + "  " + p.What, "write " + filepath.Join(p.Dir, p.Runlog)}, nil
}

// Apply writes the plan, and nothing before it.
func (m Maker) Apply(_ context.Context, dir string, team int) error {
	p, err := Make(Options{Dir: dir, Team: team})
	if err != nil {
		return err
	}
	return p.Apply()
}
