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
	return []string{"home", "phase", "phases", "states", "rules", "gate", runsKey, "runlog", "notify", "lanes"}
}

// runsKey is where run logs are kept, a fleet's at the top and a team's own in
// its table.
const runsKey = "runs"

// dropTeamsRuns takes each team's own run logs out of d, and says whether any
// team had some.
func dropTeamsRuns(d *tomledit.Document) (cut bool, err error) {
	v, _ := d.Get(teamsTable)
	teams, ok := v.(interface{ Keys() []string })
	if !ok {
		return false, nil
	}
	for _, team := range slices.Clone(teams.Keys()) {
		switch err := d.Delete(teamsTable, team, runsKey); {
		case err == nil:
			cut = true
		case !errors.Is(err, tomledit.ErrNotFound):
			return false, fmt.Errorf("the run logs of team %s: %w", team, err)
		}
	}
	return cut, nil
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
	cut, err := dropTeamsRuns(d)
	if err != nil {
		return nil, nil, err
	}
	if cut && !slices.Contains(left, runsKey) {
		left = append(left, runsKey)
	}
	if out, err = nameByKind([]byte(d.String()), repo, agents); err != nil {
		return nil, nil, err
	}
	return out, slices.Clip(left), nil
}

// nameByKind is src with each of agents named by its kind, in repo where it
// works in one, and without its old summary, folder and worktree.
func nameByKind(src []byte, repo string, agents []Agent) (out []byte, err error) {
	out = src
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
			return nil, err
		}
	}
	nth := map[string]int{}
	for i, a := range agents {
		nth[a.Kind]++
		name := fmt.Sprintf("%s-%d", a.Kind, nth[a.Kind])
		if out, err = RenameAgent(out, held[i], name); err != nil {
			return nil, err
		}
		set := map[string]string{}
		if a.InRepo {
			set["repo"] = repo
		}
		if out, err = SetEntry(out, name, set, "summary", "dir", "worktree"); err != nil {
			return nil, err
		}
	}
	return out, nil
}
