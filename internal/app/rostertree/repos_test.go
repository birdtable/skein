package rostertree

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// [repos."owner/name"] hooks names how a repo's hooks are switched
// on in the clones skein makes: a folder skein arms, a hook manager it only
// reads, or none. Unset is "", which looks for hooks/ or .githooks/. A
// folder that climbs out of the repo, a repo that is not owner/name, fails
// check, naming the line. AgentClones yields each agent skein clones for,
// with its repo's setting, and none whose folder is adopted.
//
// What it costs when this fails: a typo arms nothing and says nothing, or
// a hooks folder outside the repo is installed into every clone.
func TestARepoNamesHowItsHooksAreArmed(t *testing.T) {
	t.Parallel()
	for setting, want := range map[string]string{
		"":                         "",
		"hooks = \".githooks\"":    ".githooks",
		"hooks = \"ci/git-hooks\"": "ci/git-hooks",
		"hooks = \"lefthook\"":     "lefthook",
		"hooks = \"none\"":         "none",
	} {
		f, err := ParseRoster("skein.toml", []byte(top+"\n[repos.\"acme/hq\"]\n"+setting+"\n"+hubOnly))
		if err != nil {
			t.Fatalf("%q: %v", setting, err)
		}
		if got := f.RepoHooks("acme/hq"); got != want {
			t.Errorf("%q: RepoHooks %q, want %q", setting, got, want)
		}
		var seen []string
		f.AgentClones(paths.Dirs{Home: "/u", Data: "/u/.local/share/skein"}, func(agent, repo, main, hooks string) bool {
			seen = append(seen, agent+" "+repo+" "+hooks)
			return main != ""
		})
		if len(seen) != 1 || seen[0] != "hub acme/hq "+want {
			t.Errorf("%q: AgentClones %q", setting, seen)
		}
	}
	for bad, says := range map[string]string{
		"[repos.\"acme/hq\"]\nhooks = \"../hooks\"":   `hooks "../hooks" is not none, one of lefthook`,
		"[repos.\"acme/hq\"]\nhooks = \"/etc/hooks\"": `hooks "/etc/hooks" is not none`,
		"[repos.\"acme/hq\"]\nhooks = \"./hooks\"":    `hooks "./hooks" is not none`,
		"[repos.\"hq\"]\nhooks = \"hooks\"":           `"hq" is not owner/name`,
	} {
		_, err := ParseRoster("skein.toml", []byte(top+"\n"+bad+"\n"+hubOnly))
		if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
