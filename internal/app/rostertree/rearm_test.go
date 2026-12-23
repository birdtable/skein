package rostertree

import (
	"strings"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// [repos."owner/name"] rearm is on unless set false; true where the
// repo's hooks are none or a tool fails check, naming the line, since it
// would arm nothing.
//
// What it costs when this fails: a fleet that turned rearm off still arms
// every round, or one that turned it on for a tool's repo reads as if it
// were armed.
func TestARepoRearmsUnlessSetFalse(t *testing.T) {
	t.Parallel()
	for setting, want := range map[string]bool{"": true, "rearm = true": true, "rearm = false": false, "hooks = \"none\"\nrearm = false": false} {
		f, err := ParseRoster("skein.toml", []byte(top+"\n[repos.\"acme/hq\"]\n"+setting+"\n"+hubOnly))
		if err != nil {
			t.Fatalf("%q: %v", setting, err)
		}
		if got := f.RepoRearms("acme/hq"); got != want {
			t.Errorf("%q: RepoRearms %v, want %v", setting, got, want)
		}
	}
	if !(&domainroster.Formation{}).RepoRearms("acme/none") {
		t.Error("a repo with no table does not rearm")
	}
	for _, bad := range []string{"hooks = \"none\"\nrearm = true", "hooks = \"lefthook\"\nrearm = true"} {
		_, err := ParseRoster("skein.toml", []byte(top+"\n[repos.\"acme/hq\"]\n"+bad+"\n"+hubOnly))
		if err == nil || !strings.Contains(err.Error(), "rearm = true arms nothing") || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
