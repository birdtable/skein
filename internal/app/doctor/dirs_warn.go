package doctor

// What doctor warns of the folders skein made (G-526, #2505): the point of
// knowing a folder's owner is never deleting another roster's. A path two
// rosters claim is a cleanup from one that deletes the other's, and a
// project's folder whose owner left the registry is a folder nobody's
// cleanup weighs; each warning names what it found and the fix.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Listed is folders less the claims, which are warned of and not listed.
func Listed(folders []Folder) []Folder {
	return slices.DeleteFunc(slices.Clone(folders), func(f Folder) bool { return f.Claim })
}

// DirWarnings are doctor's warnings on folders, claims among them: a
// project folder the run's own roster claims while another is registered
// under its project's name. A project's folder two rosters claim, under
// one spelling or two, is one warning naming both and the fix; a project's
// folder whose owner is no longer in the registry is one, with the fix. An
// agent's folder is its project folder's business, and says nothing here.
func DirWarnings(folders []Folder) []string {
	var order []string
	first := map[string]Folder{}
	rosters := map[string][]string{}
	var out []string
	for _, f := range folders {
		if f.Agent != "" {
			continue
		}
		if f.Orphan && f.Roster == "" {
			out = append(out, fmt.Sprintf("%s: its owner, %s, is no longer in the registry (%s); add its roster back with %s %s add %s <skein.toml> --apply, or delete the folder once nothing in it is needed", f.Path, f.Project, f.Why, names.Tool, names.Projects, f.Project))
			continue
		}
		key := f.Real
		if key == "" {
			key = f.Path
		}
		if _, ok := first[key]; !ok {
			first[key] = f
			order = append(order, key)
		}
		if f.Roster != "" && !slices.Contains(rosters[key], f.Roster) {
			rosters[key] = append(rosters[key], f.Roster)
		}
	}
	for _, key := range order {
		if rs := rosters[key]; len(rs) > 1 {
			out = append(out, twoClaims(first[key], rs))
		}
	}
	return out
}

// twoClaims is the warning for f, a folder rs, two rosters or more, claim.
func twoClaims(f Folder, rs []string) string {
	fix := "remove and prune delete nothing in it from any roster but the one registered as " + f.Project + "; give each of them a project name of its own (project = in its skein.toml)"
	if f.Where == "home" {
		fix = "give each of them a home of its own (home = in its skein.toml)"
	}
	return fmt.Sprintf("%s, %s's %s folder, is claimed by %d rosters, %s: a cleanup from one would delete the others' folders; %s", f.Path, f.Project, f.Where, len(rs), strings.Join(rs, " and "), fix)
}
