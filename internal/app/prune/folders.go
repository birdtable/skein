package prune

// Which roster owns each folder skein made (G-526, #2504): every project's
// folder in skein's state and its home, and each agent's folder in both,
// with the project and roster that own it. A folder no registered roster
// claims is an orphan, said with why: the cleanup list, read from the
// rosters rather than guessed. It reads names only, and changes nothing.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// The two places a project's folders are, as a Folder names them.
const (
	InState = "state" // <state>/<project>, and its agents/<agent>
	InHome  = "home"  // the project's home, and its agents/<agent>
)

// A Folder is one folder skein made: where, for which project and agent,
// the roster file that owns it, and, for an orphan, why none does.
type Folder struct {
	Path    string `json:"path"`
	Where   string `json:"where"`
	Project string `json:"project"`
	// Agent is the agent whose folder it is, "" for the project's own.
	Agent  string `json:"agent,omitempty"`
	Roster string `json:"roster,omitempty"`
	Orphan bool   `json:"orphan,omitempty"`
	Why    string `json:"why,omitempty"`
	// Real is Path with its links followed: two rosters whose folders are
	// one folder under two spellings claim one path (#2505).
	Real string `json:"-"`
	// Claim is a roster's claim on a folder, as Claims says it: no folder
	// of the listing, and what doctor warns of.
	Claim bool `json:"-"`
}

// A Registry is the projects on the machine, as the folders' owners are read
// from it.
type Registry interface {
	// Projects is every registered project, its roster read.
	Projects(d paths.Dirs) ([]Registered, error)
	// Roster is the file registered under project, false where none is.
	Roster(d paths.Dirs, project string) (file string, ok bool, err error)
}

// A Registered is one registered project.
type Registered struct {
	Name, File string
	// Status is the registry's word for the roster. Read is that it was read
	// whole, and Unreadable that whose its agents are is not known.
	Status           string
	Read, Unreadable bool
	Formation        *formation.Formation
	// Err is why the file could not be used, where it was not read whole.
	Err error
}

// instance is an instance's name: its kind, a dash and four hex digits.
var instance = regexp.MustCompile(`^([a-z][a-z0-9-]*)-[0-9a-f]{4}$`)

// Folders is every folder of every project skein knows, in d, and of each
// folder of the home root that holds agents' folders and is no project's,
// by project, and what could not be read: the registry, a roster, a
// folder. A project whose roster could not be read is listed with no
// verdict on its agents (R5).
func Folders(reg Registry, d paths.Dirs) ([]Folder, []string) {
	ps, err := reg.Projects(d)
	if err != nil {
		return nil, []string{"the project registry: " + err.Error()}
	}
	var out []Folder
	var unread []string
	known := map[string]bool{}
	for _, p := range ps {
		known[p.Name] = true
		if p.Name == spool.Machine {
			continue // the machine scope's spool, skein's own and no project's
		}
		fs, u := projectFolders(d, p)
		out, unread = append(out, fs...), append(unread, u...)
	}
	strays, err := agentdir.List(d.Data)
	if err != nil {
		unread = append(unread, "the home folder: "+err.Error())
	}
	for _, e := range strays {
		if !e.Dir || known[e.Name] {
			continue
		}
		home := filepath.Join(d.Data, e.Name)
		if agents, err := agentdir.List(filepath.Join(home, "agents")); err == nil && len(agents) > 0 {
			why := "no project skein knows is named " + e.Name
			out = append(out, Folder{Path: home, Where: InHome, Project: e.Name, Orphan: true, Why: why, Real: Real(home)})
			out = append(out, agentFolders(home, InHome, e.Name, "", func(string) (bool, string) { return true, why }, &unread)...)
		}
	}
	return out, unread
}

// Claims are the claims on project's folder in skein's state when file,
// a roster run under project's name, is not the roster registered under it
// (#2505): the registered roster's and file's, which work in one folder.
// They are none while file is the registered roster, none is, or the
// registry could not be read, which Folders' unread says.
func Claims(reg Registry, d paths.Dirs, file, project string) []Folder {
	if file == "" || project == "" || d.State == "" {
		return nil
	}
	owner, err := Owner(reg, d, project, file)
	if err != nil || owner == "" {
		return nil
	}
	path := filepath.Join(d.State, project)
	at := Folder{Path: path, Where: InState, Project: project, Real: Real(path), Claim: true}
	theirs, ours := at, at
	theirs.Roster, ours.Roster = owner, Real(file)
	return []Folder{theirs, ours}
}

// projectFolders are p's folders in skein's state and in its home.
func projectFolders(d paths.Dirs, p Registered) ([]Folder, []string) {
	var unread []string
	configured := ""
	if p.Formation != nil {
		configured = p.Formation.Home
	}
	orphan := func(string) (bool, string) { return false, "" }
	switch {
	case p.Read:
		named := declared(p.Formation)
		orphan = func(agent string) (bool, string) {
			if named(agent) {
				return false, ""
			}
			return true, fmt.Sprintf("the roster at %s names no agent %s", p.File, agent)
		}
	case p.Unreadable:
		unread = append(unread, fmt.Sprintf("%s's roster, so whose its agents' folders are: %v", p.Name, p.Err))
	default:
		why := fmt.Sprintf("project %s is %s: %v", p.Name, p.Status, p.Err)
		orphan = func(string) (bool, string) { return true, why }
	}
	var out []Folder
	for _, at := range []struct{ where, dir string }{{InState, filepath.Join(d.State, p.Name)}, {InHome, home(d, p.Name, configured, &unread)}} {
		if at.dir == "" {
			continue
		}
		if ents, err := agentdir.List(filepath.Dir(at.dir)); err != nil || !slices.ContainsFunc(ents, func(e agentdir.Entry) bool { return e.Dir && e.Name == filepath.Base(at.dir) }) {
			continue // not made, or its parent not read, which the listing below says
		}
		gone, why := false, ""
		if !p.Read && !p.Unreadable {
			gone, why = orphan("")
		}
		out = append(out, Folder{Path: at.dir, Where: at.where, Project: p.Name, Roster: p.File, Orphan: gone, Why: why, Real: Real(at.dir)})
		out = append(out, agentFolders(at.dir, at.where, p.Name, p.File, orphan, &unread)...)
	}
	return out, unread
}

// agentFolders are the agents' folders under dir/agents, each owned as
// orphan says.
func agentFolders(dir, where, project, roster string, orphan func(agent string) (bool, string), unread *[]string) []Folder {
	ents, err := agentdir.List(filepath.Join(dir, "agents"))
	if err != nil {
		*unread = append(*unread, fmt.Sprintf("%s's agents' folders in its %s: %v", project, where, err))
		return nil
	}
	var out []Folder
	for _, e := range ents {
		if !e.Dir {
			continue
		}
		gone, why := orphan(e.Name)
		path := filepath.Join(dir, "agents", e.Name)
		out = append(out, Folder{Path: path, Where: where, Project: project, Agent: e.Name, Roster: roster, Orphan: gone, Why: why, Real: Real(path)})
	}
	return out
}

// home is the project's home folder, "" with what could not be read.
func home(d paths.Dirs, project, configured string, unread *[]string) string {
	h, err := d.ProjectHome(project, configured)
	if err != nil {
		*unread = append(*unread, fmt.Sprintf("%s's home: %v", project, err))
		return ""
	}
	return h
}

// declared is whether f names agent, or an instance of one of its kinds.
func declared(f *formation.Formation) func(agent string) bool {
	return func(agent string) bool {
		if f == nil {
			return false
		}
		if _, ok := f.Agent(agent); ok {
			return true
		}
		m := instance.FindStringSubmatch(agent)
		return m != nil && slices.ContainsFunc(f.Kinds, func(k formation.Kind) bool { return k.Name == m[1] })
	}
}
