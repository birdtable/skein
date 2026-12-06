package doctor

import (
	"strings"
	"testing"
)

// doctor warns of a project's folder two rosters claim, under one spelling
// or two, naming both and the fix, and of a project's folder whose owner is
// no longer in the registry, with the fix; one roster's folders and an
// agent's folder say nothing here (G-526, #2505).
//
// What it costs when this fails: two rosters share a folder unseen, and a
// cleanup from one deletes what the other's agents hold.
func TestDoctorWarnsOfAFolderTwoRostersClaimOrNoneOwns(t *testing.T) {
	t.Parallel()
	folders := []Folder{
		{Path: "/s/acme", Where: "state", Project: "acme", Roster: "/r/acme/skein.toml", Real: "/s/acme"},
		{Path: "/s/acme/agents/builder", Where: "state", Project: "acme", Agent: "builder", Roster: "/r/acme/skein.toml"},
		{Path: "/h/shared", Where: "home", Project: "acme", Roster: "/r/acme/skein.toml", Real: "/h/shared"},
		{Path: "/link/shared", Where: "home", Project: "shop", Roster: "/r/shop/skein.toml", Real: "/h/shared"},
		{Path: "/link/shared/agents/x", Where: "home", Project: "shop", Agent: "x", Roster: "/r/shop/skein.toml", Real: "/h/shared/agents/x"},
		{Path: "/h/shared/agents/x", Where: "home", Project: "acme", Agent: "x", Roster: "/r/acme/skein.toml", Orphan: true, Why: "the roster at /r/acme/skein.toml names no agent x", Real: "/h/shared/agents/x"},
		{Path: "/s/gone", Where: "state", Project: "gone", Orphan: true, Why: "project gone is unregistered: a spool at /s/gone and no entry in projects.toml"},
		{Path: "/s/gone/agents/y", Where: "state", Project: "gone", Agent: "y", Orphan: true, Why: "project gone is unregistered"},
	}
	got := DirWarnings(folders)
	want := []string{
		"/s/gone: its owner, gone, is no longer in the registry (project gone is unregistered: a spool at /s/gone and no entry in projects.toml); add its roster back with skein projects add gone <skein.toml> --apply, or delete the folder once nothing in it is needed",
		"/h/shared, acme's home folder, is claimed by 2 rosters, /r/acme/skein.toml and /r/shop/skein.toml: a cleanup from one would delete the others' folders; give each of them a home of its own (home = in its skein.toml)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	claims := []Folder{
		{Path: "/s/acme", Where: "state", Project: "acme", Roster: "/r/acme/skein.toml", Real: "/s/acme", Claim: true},
		{Path: "/s/acme", Where: "state", Project: "acme", Roster: "/elsewhere/skein.toml", Real: "/s/acme", Claim: true},
	}
	got = DirWarnings(append(folders[:2:2], claims...))
	if len(got) != 1 || !strings.Contains(got[0], "/s/acme, acme's state folder, is claimed by 2 rosters, /r/acme/skein.toml and /elsewhere/skein.toml") || !strings.Contains(got[0], "but the one registered as acme") {
		t.Errorf("the run's roster claiming a registered project's folder: %q", got)
	}
	if listed := Listed(append(folders[:2:2], claims...)); len(listed) != 2 || listed[1].Agent != "builder" {
		t.Errorf("the claims are listed as folders: %+v", listed)
	}
	if got := DirWarnings(folders[:2]); len(got) != 0 {
		t.Errorf("one roster's own folders warn: %q", got)
	}
}
