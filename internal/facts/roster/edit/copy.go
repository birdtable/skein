package edit

import (
	"errors"
	"fmt"
	"slices"

	tomledit "github.com/npikall/toml-edit"
)

// An Agent is one [agents] line as a copy needs it: its name, its kind, and
// whether it works in a repo.
type Agent struct {
	Name, Kind string
	InRepo     bool
}

// itsOwn are the top-level keys that say where one fleet keeps its state and
// whom it tells: in a copy they would have two fleets share a phase, a run log,
// a home or a person's notices. What a phase allows goes with the phase.
func itsOwn() []string {
	return []string{"home", "phase", "phases", "states", "rules", "gate", "runs", "runlog", "notify", "lanes"}
}

// CopySetup is src as the setup of another fleet: called fleet, its agents
// named by their kind (builder-1, builder-2) and working in repo, each without
// its old summary, folder and worktree. left are the keys of its own that src
// set and the copy does not. An agent that is not on one line is an error.
func CopySetup(src []byte, fleet, repo string, agents []Agent) (out []byte, left []string, err error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, nil, err
	}
	key := "fleet"
	if _, ok := d.Get(key); !ok {
		key = "project" // its name until 0.6, still read
	}
	if err := d.Set([]string{key}, fleet); err != nil {
		return nil, nil, fmt.Errorf("the fleet's name: %w", err)
	}
	for _, k := range itsOwn() {
		switch err := d.Delete(k); {
		case err == nil:
			left = append(left, k)
		case !errors.Is(err, tomledit.ErrNotFound):
			return nil, nil, fmt.Errorf("%s: %w", k, err)
		}
	}
	out = []byte(d.String())
	// Through a name nothing has, since one agent's new name can be another's old.
	taken, held := map[string]bool{}, make([]string, len(agents))
	for _, a := range agents {
		taken[a.Name] = true
	}
	for i, a := range agents {
		for n := i; held[i] == "" || taken[held[i]]; n++ {
			held[i] = fmt.Sprintf("copied-%d", n)
		}
		taken[held[i]] = true
		if out, err = RenameAgent(out, a.Name, held[i]); err != nil {
			return nil, nil, err
		}
	}
	nth := map[string]int{}
	for i, a := range agents {
		nth[a.Kind]++
		name := fmt.Sprintf("%s-%d", a.Kind, nth[a.Kind])
		if out, err = RenameAgent(out, held[i], name); err != nil {
			return nil, nil, err
		}
		set := map[string]string{}
		if a.InRepo {
			set["repo"] = repo
		}
		if out, err = SetEntry(out, name, set, "summary", "dir", "worktree"); err != nil {
			return nil, nil, err
		}
	}
	return out, slices.Clip(left), nil
}
