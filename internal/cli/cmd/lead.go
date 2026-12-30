package cmd

// Who leads whom, changed in skein.toml: a team that has a lead gets another,
// and one agent reports to another. Each says its lines first, and --dry-run
// writes nothing.

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A rosterEdit is a change to skein.toml that is made and not written yet: the
// tree before it and after it, and the bytes to write.
type rosterEdit struct {
	dirs          paths.Dirs
	file          string
	before, after *roster.Tree
	next          []byte
}

// moves says what the change takes of each agent, members by name whether or
// not their config changes, and is the agents it restarts.
func (e rosterEdit) moves(members []formation.Agent) []move {
	moves := keeps(e.dirs, e.before, e.after, members)
	for _, w := range restartWrites(e.dirs, e.file, moves) {
		con.Info("%s", con.Attn("warning: "+w))
	}
	return moves
}

// write writes the roster, restarts moves and ends on done.
func (e rosterEdit) write(ctx context.Context, moves []move, done string) int {
	if err := edit.Save(e.file, e.next); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(e.file), err)
	}
	if why := (restarter{dirs: e.dirs}).restart(ctx, e.after.Formation, moves); why != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("wrote "+e.before.Formation.Name()+", and "+why)))
	}
	return ui.End(ui.Done(done))
}

// changeTeam gives a team that is there what o names: another lead, another
// share, the fleet another cap.
func changeTeam(ctx context.Context, d paths.Dirs, t *roster.Tree, was formation.Team, o TeamOptions) int {
	f := t.Formation
	table := "[teams." + o.Team + "]"
	switch {
	case o.Lead == "" && o.Share == 0 && o.Cap == 0:
		return ending.As(ending.Usage, ui.Die("%s is in %s already: name what changes, --lead, --share or --cap. %s adds an agent to it", table, f.Name(),
			names.Expand(names.Tool+" {add} <name> --kind <kind> --team "+o.Team)))
	case o.Share < 0 || o.Share > 1:
		return ending.As(ending.Usage, ui.Die("--share %v is not above 0 and at most 1", o.Share))
	case o.Cap < 0:
		return ending.As(ending.Usage, ui.Die("--cap %d: a cap is at least 1", o.Cap))
	}
	var under []reporting
	if o.Lead != "" && o.Lead != was.Lead {
		var why string
		if under, why = newLead(f, o.Team, was.Lead, o.Lead); why != "" {
			return ending.As(ending.Usage, ui.Die("%s", why))
		}
	}
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	next, err := edit.SetTeam(src, o.Team, o.Share, o.Lead)
	if err == nil && o.Cap > 0 && o.Cap != f.Cap {
		next, err = edit.SetTop(next, "cap", strconv.Itoa(o.Cap))
	}
	if err == nil {
		next, err = setReports(next, o.Team, under)
	}
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err))
	}
	if string(next) == string(src) {
		return ui.End(ui.Done(o.Team + " is as asked already, so nothing changed"))
	}
	after, code := loadNext(d, o.File, next)
	if after == nil {
		return code
	}
	now := after.Formation.Teams[o.Team]
	if now.Lead != was.Lead {
		con.Change("set %s's lead in %s  %s → %s", table, f.Name(), orNone(was.Lead), now.Lead)
	}
	if now.Share != was.Share {
		con.Change("set %s's share in %s  %s → %s", table, f.Name(), edit.ShareText(was.Share), edit.ShareText(now.Share))
	}
	if after.Formation.Cap != f.Cap {
		con.Change("set cap in %s  %d → %d", f.Name(), f.Cap, after.Formation.Cap)
	}
	return applyReports(ctx, rosterEdit{dirs: d, file: o.File, before: t, after: after, next: next}, under, o.Team+" is changed in "+f.Name())
}

func orNone(name string) string {
	if name == "" {
		return "none"
	}
	return name
}

// A reporting is an agent and who it reports to from now on.
type reporting struct {
	agent formation.Agent
	to    string
}

// newLead is who reports to whom once lead leads team in place of was, "" for
// a team that had none: lead reports to whoever was did, was reports to lead,
// and so does each of the team that reported to was, or to nobody. Where lead
// is above was already it stays where it is, which keeps the tree a tree.
func newLead(f *formation.Formation, team, was, lead string) ([]reporting, string) {
	a, ok := f.Agent(lead)
	switch {
	case !ok:
		return nil, fmt.Sprintf("%s is not in %s: %s adds it", lead, f.Name(), names.Expand(names.Tool+" {add} "+lead+" --kind <kind> --team "+team))
	case a.Team != "" && a.Team != team:
		return nil, fmt.Sprintf("%s is on team %s, and a team's lead is one of its own agents", lead, a.Team)
	}
	above := formation.Operator
	if old, ok := f.Agent(was); ok {
		above = old.Parent()
	}
	var out []reporting
	if leads(f, lead, was) {
		above = a.Parent()
	}
	out = append(out, reporting{a, above})
	for _, m := range f.Agents {
		if m.Team != team || m.Name == lead {
			continue
		}
		// one that is above was has the new lead under it, and stays there
		top := m.Parent() == formation.Operator && !leads(f, m.Name, was)
		if m.Name == was || m.Parent() == was || top {
			out = append(out, reporting{m, lead})
		}
	}
	for _, r := range out {
		if !r.agent.Entry() {
			return nil, blockWhy(r.agent.Name)
		}
	}
	return out, ""
}

// leads is whether name is above agent, at any height.
func leads(f *formation.Formation, name, agent string) bool {
	for a, ok := f.Agent(agent); ok; a, ok = f.Agent(a.Parent()) {
		if a.Parent() == name {
			return true
		}
	}
	return false
}

// blockWhy is why an edit leaves name's [[agent]] block alone.
func blockWhy(name string) string {
	return name + " is an [[agent]] block, and " + names.Tool + " edits [agents] lines: write it as an [agents] line first"
}

// setReports is src with each of rs reporting to its new lead, and on team
// where one is named. The operator is who an agent with no reports_to has.
func setReports(src []byte, team string, rs []reporting) ([]byte, error) {
	for _, r := range rs {
		set, unset := map[string]string{}, []string{}
		if team != "" && r.agent.Team != team {
			set["team"] = team
		}
		switch {
		case r.to == r.agent.Parent():
		case r.to == formation.Operator:
			unset = append(unset, "reports_to")
		default:
			set["reports_to"] = r.to
		}
		if len(set)+len(unset) == 0 {
			continue
		}
		next, err := edit.SetEntry(src, r.agent.Name, set, unset...)
		if err != nil {
			return nil, err
		}
		src = next
	}
	return src, nil
}

// applyReports says each line e changes of rs, then writes it.
func applyReports(ctx context.Context, e rosterEdit, rs []reporting, done string) int {
	f := e.before.Formation
	var members []formation.Agent
	for _, r := range rs {
		if now, ok := e.after.Formation.Agent(r.agent.Name); ok && (now.Parent() != r.agent.Parent() || now.Team != r.agent.Team) {
			var says []string
			if now.Team != r.agent.Team {
				says = append(says, "joins team "+now.Team)
			}
			if now.Parent() != r.agent.Parent() {
				says = append(says, "reports to "+r.agent.Parent()+" → "+now.Parent())
			}
			con.Change("set %s in %s  %s", r.agent.Name, f.Name(), strings.Join(says, ", "))
			members = append(members, r.agent)
		}
	}
	moves := e.moves(members) //nolint:contextcheck // the read of each session bounds its own wait
	if con.DryRun() {
		return dryRan("nothing written")
	}
	return e.write(ctx, moves, done)
}

// UpdateOptions are agent update's argument and flags.
type UpdateOptions struct{ File, Name, Lead string }

// Update has the agent o.Name report to o.Lead, or to nobody where that is
// the operator. A lead that is under the agent is refused: each would then
// report to the other.
func Update(ctx context.Context, d paths.Dirs, o UpdateOptions) int {
	t, code := loadTree(d, o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if t == nil {
		return code
	}
	f := t.Formation
	ui.Fleet.Store(f.Project)
	a, why := updateRefusal(f, o)
	if why != "" {
		return ending.As(ending.Usage, ui.End(ui.Refused(why)))
	}
	if a.Parent() == o.Lead {
		return ui.End(ui.Done(a.Name + " reports to " + o.Lead + " already"))
	}
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	rs := []reporting{{a, o.Lead}}
	next, err := setReports(src, "", rs)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err))
	}
	after, code := loadNext(d, o.File, next)
	if after == nil {
		return code
	}
	return applyReports(ctx, rosterEdit{dirs: d, file: o.File, before: t, after: after, next: next}, rs, a.Name+" reports to "+o.Lead)
}

// updateRefusal is the agent o names, or why it can't report to o.Lead.
func updateRefusal(f *formation.Formation, o UpdateOptions) (formation.Agent, string) {
	a, ok := f.Agent(o.Name)
	_, known := f.Agent(o.Lead)
	switch {
	case !ok:
		return a, f.Project + " has no agent called " + o.Name
	case o.Lead == "":
		return a, "name who " + o.Name + " reports to: --lead <agent>, or --lead " + formation.Operator + " for nobody"
	case !known && o.Lead != formation.Operator:
		return a, f.Project + " has no agent called " + o.Lead + " to report to"
	case o.Lead == o.Name:
		return a, o.Name + " can't report to itself"
	case leads(f, o.Name, o.Lead):
		return a, o.Lead + " is under " + o.Name + " already, so each would report to the other"
	case !a.Entry():
		return a, blockWhy(o.Name)
	}
	return a, ""
}
