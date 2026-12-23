package cmd

// skein agent --all-fleets: the tree of every fleet skein knows, one after
// the other, or each fleet's report in one --json document.

import (
	"context"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// FleetsReport is the --json form of --all-fleets, schema 1.
type FleetsReport struct {
	Schema int `json:"schema"`
	// Fleets are the registered fleets by name, each as its own --json gives
	// it. One whose roster or sessions can't be read has no agents, and says
	// why in Unread.
	Fleets []StatusReport `json:"fleets"`
}

// allFleets says every registered fleet's agents as Status says one's. A
// fleet that can't be read is said in its place and the rest still are, and
// the run ends failed.
func allFleets(d paths.Dirs, o StatusOptions) int {
	ps, err := projectscope.Registered(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	if len(ps) == 0 && !o.JSON {
		return ui.End(ui.NeedsYou("skein knows no fleet yet", names.Expand(names.Tool+" {init} in a repo's folder")))
	}
	all, worst := FleetsReport{Schema: 1, Fleets: []StatusReport{}}, 0
	for i, p := range ps {
		if !o.JSON && !o.Plain {
			if i > 0 {
				con.Log("")
			}
			con.Log("%s", con.Bold(p.Name))
		}
		of := o
		of.File, of.Above = p.File, 1 // its name
		r, code := oneOfAll(d, p, of)
		if code != 0 {
			worst = ending.Code(ending.Failed)
		}
		all.Fleets = append(all.Fleets, r)
	}
	if o.JSON {
		if code := printJSON(all); code != 0 {
			return code
		}
	}
	return worst
}

// oneOfAll is p's report, said where o asks for no --json, and the exit code
// its own run would end on.
func oneOfAll(d paths.Dirs, p projectscope.Project, o StatusOptions) (StatusReport, int) {
	unread := StatusReport{Schema: 1, Project: p.Name, Agents: []AgentStatus{}, Others: []OtherSession{}}
	if p.Status != projectscope.OK {
		why := p.Status
		if p.Err != nil {
			why += ": " + p.Err.Error()
		}
		if !o.JSON {
			ui.Warn("%s is not read, %s", p.Name, why)
		}
		unread.Unread = []string{why}
		return unread, ending.Code(ending.Failed)
	}
	r, line, resting, code := readSaid(context.Background(), d, o) //nolint:forbidigo // as Status: the command has no context of its own
	switch {
	case code != 0:
		unread.Unread = []string{"its agents could not be read: " + names.Tool + " " + names.Agent + " --fleet " + p.Name + " says why"}
		return unread, code
	case !o.JSON:
		return r, sayStatus(d, r, o, line, resting)
	case r.NoList != "":
		return r, ending.Code(ending.Failed)
	}
	return r, 0
}
