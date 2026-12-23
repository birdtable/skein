// Package owners says who an agent of a project on this machine answers to,
// read from the machine's registry and that project's own roster: its lead
// and the roster its name resolves in. skein job names each slot's
// holders and waiters by it, since the slots are the machine's and a holder
// may be another project's; skein send names it when it refuses a note to
// another project's agent. Whether a note may cross a project's boundary,
// and under whose guards, is D19's scope rule and not decided here.
package owners

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Owner is one project's agent as anyone on the machine reads it: the
// lead it reports to, as project/lead or the operator, and the roster its
// name resolves in; or, where they could not be read, why (R5).
type Owner struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Lead    string `json:"lead,omitempty"`
	Roster  string `json:"roster,omitempty"`
	Unread  string `json:"unread,omitempty"`
}

// Line is o as skein job prints it: "lead acme/hub, in <roster>", or
// "lead unread: <why>".
func (o Owner) Line() string {
	if o.Unread != "" {
		return "lead unread: " + o.Unread
	}
	return "lead " + o.Lead + ", in " + o.Roster
}

// Note is h's lead and roster as skein job prints them, ahead of the rest
// of its line: "" for a person's own shell, which no roster holds.
func (b *Book) Note(h spec.SlotHolder) string {
	if h.Agent == "" {
		return ""
	}
	return b.Of(h.Project, h.Agent).Line() + "; "
}

// Into is skein job --json's listing with the owner of each agent among
// hs under "owners", by project/agent, where any holds or waits.
func (b *Book) Into(listing map[string]any, hs []spec.SlotHolder) map[string]any {
	own := map[string]Owner{}
	for _, h := range hs {
		if h.Agent != "" {
			own[h.Who()] = b.Of(h.Project, h.Agent)
		}
	}
	if len(own) > 0 {
		listing["owners"] = own
	}
	return listing
}

// A Book is the machine's registry, read once, and each project's roster,
// read once when first asked for: one command's worth of lookups.
type Book struct {
	d       paths.Dirs
	read    bool
	files   map[string]string
	err     error
	rosters map[string]loaded
}

type loaded struct {
	f   *formation.Formation
	err error
}

// New is a Book of the projects registered in d's state folder.
func New(d paths.Dirs) *Book { return &Book{d: d, rosters: map[string]loaded{}} }

// Of is the owner of agent, of project.
func (b *Book) Of(project, agent string) Owner {
	o := Owner{Project: project, Agent: agent}
	f, err := b.roster(project)
	if err != nil {
		o.Unread = err.Error()
		return o
	}
	o.Roster = f.Path()
	a, ok := f.Agent(agent)
	if !ok {
		o.Unread = fmt.Sprintf("%s declares no agent called %s", f.Path(), agent)
		return o
	}
	o.Lead = a.Parent()
	if o.Lead != formation.Operator {
		o.Lead = project + "/" + o.Lead
	}
	return o
}

// roster is project's roster, as the registry places it.
func (b *Book) roster(project string) (*formation.Formation, error) {
	if project == "" {
		return nil, errors.New("it names no project")
	}
	if err := b.registered(); err != nil {
		return nil, err
	}
	if l, ok := b.rosters[project]; ok {
		return l.f, l.err
	}
	var l loaded
	if file, ok := b.files[project]; !ok {
		l.err = fmt.Errorf("no project called %s is registered on this machine", project)
	} else {
		// no machine level: who an agent reports to is the project's, and
		// its agent and kind files', never the machine's
		t, err := config.Load(config.Paths{Roster: file, Dirs: b.d})
		if err != nil {
			l.err = fmt.Errorf("%s does not load: %w", file, err)
		} else {
			l.f = t.Formation
		}
	}
	b.rosters[project] = l
	return l.f, l.err
}

// registered reads the machine's registry, the one the build wired
// (spec.ProjectRosters), once.
func (b *Book) registered() error {
	if !b.read {
		var reg spec.ProjectRosters
		if reg, b.err = spec.WiredProjectRosters(b.d.State); b.err == nil {
			b.files, b.err = reg.Rosters()
		}
		b.read = true
	}
	if b.err != nil {
		return fmt.Errorf("the machine's registry of projects: %w", b.err)
	}
	return nil
}

// Refusal is why skein send, run in the roster f by caller, takes no
// note for name, which f does not declare: name is another project's
// agent, as <project>/<agent>, or a bare name another registered project
// declares. It names that agent's lead where it is read, and the lead to
// ask instead: the caller's own, or the agent's for a person. "" where name
// is neither, and the refusal is f's own "no agent called".
func (b *Book) Refusal(f *formation.Formation, name, caller string) string {
	var found []Owner
	if project, agent, ok := strings.Cut(name, "/"); ok && project != f.Project {
		found = []Owner{b.Of(project, agent)}
	} else if !ok {
		found = b.declaring(f.Project, name)
	}
	if len(found) == 0 {
		return ""
	}
	var their, forms []string
	for _, o := range found {
		s := o.Project + "/" + o.Agent + " is " + o.Project + "'s agent"
		if o.Unread != "" {
			s += ", whose lead is unread: " + o.Unread
		} else {
			s += ", whose lead is " + o.Lead + " (" + o.Roster + ")"
			forms = append(forms, "skein agent send --fleet "+o.Project+" "+o.Agent+" \"<text>\" --apply")
		}
		their = append(their, s)
	}
	// A send --project is how the note goes where it is allowed, so the
	// refusal says that and nothing more: asking a lead is only the way left
	// where no lead can be read to send through.
	if len(forms) > 0 {
		return fmt.Sprintf("%s declares no agent called %s, and skein agent send without --fleet reaches only its own project's agents: %s. A note across projects is the scope rule's: send it from here with %s",
			f.Project, name, strings.Join(their, "; "), strings.Join(forms, " or "))
	}
	ask := "reach it through its lead"
	if a, ok := f.Agent(caller); ok {
		ask = "ask your own lead, " + a.Parent() + ", to reach it"
	}
	return fmt.Sprintf("%s declares no agent called %s, and skein agent send without --fleet reaches only its own project's agents: %s. A note across projects is the scope rule's, so %s",
		f.Project, name, strings.Join(their, "; "), ask)
}

// declaring is every registered project but mine whose roster declares
// name, by its owner, in the registry's order, by project name: a roster
// that does not load is passed over, since it declares nothing that can be
// read.
func (b *Book) declaring(mine, name string) []Owner {
	if b.registered() != nil {
		return nil
	}
	var out []Owner
	for _, project := range slices.Sorted(maps.Keys(b.files)) {
		if project == mine {
			continue
		}
		if f, err := b.roster(project); err == nil && slices.ContainsFunc(f.Agents, func(a formation.Agent) bool { return a.Name == name }) {
			out = append(out, b.Of(project, name))
		}
	}
	return out
}
