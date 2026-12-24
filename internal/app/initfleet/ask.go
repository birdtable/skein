package initfleet

// What a person asks the app's New fleet for, and the words it answers in:
// who a fleet may begin with, the folder's repo and what this computer has.
// Nothing here reads or writes anything.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Ask is one new fleet as a person asked for it.
type Ask struct {
	// Dir is its folder, as typed, and Name its name, "" for the folder's.
	Dir, Name string
	// Setup is which of Setups it begins with, and From the fleet whose setup
	// is copied, for the one that copies.
	Setup int
	From  string
}

// A Setup is a team a fleet may begin with: the row a person picks and, as
// Team, what --agents takes for it.
type Setup struct {
	Text, Note string
	Team       int
	// Copy is the one that takes another fleet's setup, which From names.
	Copy bool
}

// leadTeam is the smallest team with a lead and more than one agent that
// writes code: a lead, two builders and e2e.
const leadTeam = 4

// Setups are the teams the app offers, the smallest first.
func (Maker) Setups() []Setup {
	return []Setup{
		{Text: "One agent that writes code", Note: "the smallest fleet that ships work", Team: 1},
		{Text: "A lead and agents that write code", Note: "you talk to the lead", Team: leadTeam},
		{Text: "Copy another fleet's setup …", Note: "its kinds and teams, under new names", Copy: true},
	}
}

// team is the size of the setup asked for, 1 for one there is none of.
func (m Maker) team(a Ask) int {
	if s := m.Setups(); a.Setup > 0 && a.Setup < len(s) && !s[a.Setup].Copy {
		return s[a.Setup].Team
	}
	return 1
}

// A Line is one thing setting a fleet up writes, or did, and what it is.
type Line struct{ Name, What string }

// A Repo is the git repo a folder is in, as it was read.
type Repo struct {
	// Is is whether the folder is in one, Unread where git did not say.
	Is spec.Tri
	// Top is the repo's own folder where that is another, "" where it is this one.
	Top string
	// Origin is its origin as owner/name, "" where it has none, which NoOrigin
	// says, or where it was not read as one.
	Origin   string
	NoOrigin bool
	// Branch is the one checked out, "" where that was not read, and Changed
	// how many files differ from the last commit, nil where that was not.
	Branch  string
	Changed *int
}

// Words are r on one line.
func (r Repo) Words() string {
	switch r.Is {
	case spec.Yes:
	case spec.No:
		return "not a git repo"
	default:
		return "a git repo or not: unread"
	}
	is := "a git repo"
	if r.Top != "" {
		is = "in the git repo " + r.Top
	}
	remote := "its origin unread"
	switch {
	case r.Origin != "":
		remote = "origin " + r.Origin
	case r.NoOrigin:
		remote = "no origin"
	}
	branch := r.Branch
	if branch == "" {
		branch = "its branch unread"
	}
	tree := "changes unread"
	switch {
	case r.Changed == nil:
	case *r.Changed == 0:
		tree = "clean"
	case *r.Changed == 1:
		tree = "1 file changed"
	default:
		tree = fmt.Sprintf("%d files changed", *r.Changed)
	}
	return is + " · " + remote + " · " + branch + ", " + tree
}

// A Tool is a program a fleet runs on, as it was looked for here.
type Tool struct {
	Name string
	// Here is whether this computer has it, Unread where the look failed.
	Here spec.Tri
	// Version is what it says it is, "" where it says none.
	Version string
	// Asked is whether it has a login to ask for, and Login whether it is
	// signed in there.
	Asked bool
	Login spec.Tri
}

// words are t as the found line says it.
func (t Tool) words() string {
	switch t.Here {
	case spec.Yes:
	case spec.No:
		return "no " + t.Name
	default:
		return t.Name + " unread"
	}
	s := strings.TrimSpace(t.Name + " " + t.Version)
	switch {
	case !t.Asked:
		return s
	case t.Login == spec.Yes:
		return s + ", signed in"
	case t.Login == spec.No:
		return s + ", not signed in"
	}
	return s + ", sign-in unread"
}

// ToolWords are what this computer has, on one line. A launcher that is not
// here is left out where another is, since a fleet needs one.
func ToolWords(agent Tool, launchers []Tool) string {
	words, missing, here := []string{agent.words()}, []string(nil), false
	for _, l := range launchers {
		if l.Here == spec.No {
			missing = append(missing, l.words())
			continue
		}
		here = true
		words = append(words, l.words())
	}
	if !here {
		words = append(words, missing...)
	}
	if agent.Here == spec.Yes || here {
		return "found " + strings.Join(words, " · ")
	}
	return strings.Join(words, " · ")
}
