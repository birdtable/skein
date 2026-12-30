package cmd

// skein team and skein kind, each noun's list: what the roster declares, read
// from its files alone. They ask no runtime and change nothing.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// TeamRow is one team of the roster, as skein team --json gives it. Share is
// its part of the cap, 0 where it has none.
type TeamRow struct {
	Team   string   `json:"team"`
	Lead   string   `json:"lead,omitempty"`
	Share  float64  `json:"share,omitempty"`
	Agents []string `json:"agents"`
}

// KindRow is one kind an agent of the fleet can be of, as skein kind --json
// gives it: From is the file that declares it, or skein's own starter.
type KindRow struct {
	Kind   string   `json:"kind"`
	From   string   `json:"from"`
	Agents []string `json:"agents"`
}

// Teams lists the teams of the roster at file, by name, and says how many of
// its agents are on none.
func Teams(d paths.Dirs, file string, asJSON bool) int {
	f, code := load(d, file)
	if f == nil {
		return code
	}
	rows, none := teamRows(f)
	if asJSON {
		return printJSON(rows)
	}
	if len(rows) == 0 {
		return ui.End(ui.Done(f.Project + " has no teams; " + names.Tool + " " + names.Promote + " <team> --lead <agent> makes one"))
	}
	for _, r := range rows {
		says := "lead " + cmp.Or(r.Lead, "none")
		if r.Share > 0 {
			says += fmt.Sprintf(", %.0f%% of the cap", r.Share*100)
		}
		con.Log("%s %s: %s", con.Column(r.Team, 16), says, agentList(r.Agents))
	}
	if none > 0 {
		con.Info("%s", con.Note(plural(none, "agent is", "agents are")+" on no team"))
	}
	return 0
}

// TeamShown is one team, as skein team show --json gives it: its row, the
// fleet's cap, and Seats, how many of the team's agents its share lets run at
// once.
type TeamShown struct {
	TeamRow
	Fleet string `json:"fleet"`
	Cap   int    `json:"cap"`
	Seats int    `json:"seats"`
}

// ShowTeam says team's lead, its agents, and its share of the cap.
func ShowTeam(d paths.Dirs, file, team string, asJSON bool) int {
	f, code := load(d, file)
	if f == nil {
		return code
	}
	rows, _ := teamRows(f)
	i := slices.IndexFunc(rows, func(r TeamRow) bool { return r.Team == team })
	if i < 0 {
		return ending.As(ending.Usage, ui.End(ui.Refused(f.Project+" has no team called "+team+": "+names.Tool+" "+names.Team+" lists them")))
	}
	s := TeamShown{TeamRow: rows[i], Fleet: f.Project, Cap: f.Cap, Seats: guardcontract.Seats(rows[i].Share, f.Cap)}
	if asJSON {
		return printJSON(s)
	}
	con.Log("%s  a team of %s", s.Team, s.Fleet)
	for _, l := range [][2]string{
		{"lead", orNone(s.Lead)},
		{"agents", agentList(s.Agents)},
		{"share", fmt.Sprintf("%.0f%% of the cap: %d of the %d agents that may run at once", s.Share*100, s.Seats, s.Cap)},
	} {
		con.Log("  %s %s", con.Column(l[0], 8), l[1])
	}
	return 0
}

// teamRows is f's teams by name, and how many agents are on none.
func teamRows(f *formation.Formation) (rows []TeamRow, none int) {
	on := map[string][]string{}
	for _, a := range f.Agents {
		on[a.Team] = append(on[a.Team], a.Name)
	}
	rows = make([]TeamRow, 0, len(f.Teams))
	for name, t := range f.Teams {
		rows = append(rows, TeamRow{Team: name, Lead: t.Lead, Share: t.Share, Agents: named(on[name])})
	}
	slices.SortFunc(rows, func(a, b TeamRow) int { return strings.Compare(a.Team, b.Team) })
	return rows, len(on[""])
}

// Kinds lists the kinds an agent of the roster at file can be of, by name.
func Kinds(d paths.Dirs, file string, asJSON bool) int {
	t, code := loadTree(d, file)
	if t == nil {
		return code
	}
	rows := kindRows(t)
	if asJSON {
		return printJSON(rows)
	}
	for _, r := range rows {
		con.Log("%s %s %s", con.Column(r.Kind, 16), con.Column(r.From, 28), agentList(r.Agents))
	}
	return 0
}

func kindRows(t *roster.Tree) []KindRow {
	of := map[string][]string{}
	for _, a := range t.Formation.Agents {
		of[a.Role] = append(of[a.Role], a.Name)
	}
	rows := make([]KindRow, 0, len(t.Kinds()))
	for _, name := range t.Kinds() {
		from, _, filed := t.KindFile(name)
		if _, starter := rostertree.Starter(name); !filed && starter {
			from = names.Tool + "'s starter"
		}
		rows = append(rows, KindRow{Kind: name, From: cmp.Or(from, formation.FileName), Agents: named(of[name])})
	}
	return rows
}

// named is agents, an empty list for none, which --json writes as [].
func named(agents []string) []string { return append([]string{}, agents...) }

// agentList is agents in words.
func agentList(agents []string) string {
	if len(agents) == 0 {
		return "no agents"
	}
	return strings.Join(agents, ", ")
}

// wrongNoun is the refusal of a kind where an agent is named, or an agent
// where a kind is, with the command that shows it; "" for the right one, and
// for a name that is neither, which the config's own reading says.
func wrongNoun(t *roster.Tree, name string, kind bool) string {
	_, agent := t.Formation.Agent(name)
	isKind := slices.Contains(t.Kinds(), name)
	switch {
	case kind && agent && !isKind:
		return name + " is an agent, not a kind: " + names.Tool + " " + names.Show + " " + name + " shows it"
	case !kind && isKind && !agent:
		return name + " is a kind, not an agent: " + names.Tool + " " + names.KindShow + " " + name + " shows it"
	}
	return ""
}

// refuseNoun ends a command given the wrong one of the two, 0 for the right.
func refuseNoun(t *roster.Tree, name string, kind bool) int {
	if why := wrongNoun(t, name, kind); why != "" {
		return ending.As(ending.Usage, ui.End(ui.Refused(why)))
	}
	return 0
}
