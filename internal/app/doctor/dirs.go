package doctor

// Which roster owns each folder skein made (G-526, #2504): the section of
// doctor that answers it before a cleanup, from the folders app/prune reads
// and hands in. There is no dirs command: this section is the one place a
// person looks.

import "fmt"

// A Folder is one folder skein made, as app/prune reads it: where, for
// which project and agent, the roster file that owns it, and, for an
// orphan, why none does.
type Folder struct {
	Path    string `json:"path"`
	Where   string `json:"where"`
	Project string `json:"project"`
	Agent   string `json:"agent,omitempty"`
	Roster  string `json:"roster,omitempty"`
	Orphan  bool   `json:"orphan,omitempty"`
	Why     string `json:"why,omitempty"`
	// Real is Path with its links followed, "" where it was not read.
	Real string `json:"-"`
	// Claim is a roster's claim on a folder, warned of and never listed.
	Claim bool `json:"-"`
}

// DirLines are doctor's lines for folders: one for each project's own
// folder, with the roster that owns it and how many agents' folders it
// holds, and one for each orphan, with why no roster owns it. The agents'
// folders of a project folder that is itself an orphan are counted on its
// line, not said again.
func DirLines(folders []Folder) (owned, orphans []string) {
	agents, lost := map[string]int{}, map[string]bool{}
	for _, f := range folders {
		key := f.Project + " " + f.Where
		switch {
		case f.Agent == "" && f.Orphan:
			lost[key] = true
		case f.Agent != "":
			agents[key]++
		}
	}
	for _, f := range folders {
		key := f.Project + " " + f.Where
		switch {
		case f.Agent == "" && f.Orphan:
			orphans = append(orphans, fmt.Sprintf("%s (%s's %s, with %s): %s", f.Path, f.Project, f.Where, plural(agents[key], "agent's folder", "agents' folders"), f.Why))
		case f.Orphan && !lost[key]:
			orphans = append(orphans, fmt.Sprintf("%s (%s's %s): %s", f.Path, f.Project, f.Where, f.Why))
		case f.Agent == "":
			owned = append(owned, fmt.Sprintf("%s %s %s, %s, owned by %s", f.Project, f.Where, f.Path, plural(agents[key], "agent's folder", "agents' folders"), f.Roster))
		}
	}
	return owned, orphans
}

// plural is n with one or many.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprint(n) + " " + many
}
