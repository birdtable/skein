package repo

// The README describes skein for anyone, and what it shows works.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// personal are phrasings that make a page read as one person's notes: who
// runs it, their machine, their history. The README, CONTRIBUTING.md and the
// map of the code describe skein for any user and any project, with the
// house's made-up names (acme, hub, builder-2, box). Design docs may keep the
// first user's context (AGENTS.md, Workflow), and docs/agents are the
// house's, copied as they are.
var personal = regexp.MustCompile(`(?i)\b(the operator|the first user|first user's|my (mac|machine|fleet|project|agents?)|mac mini|\d+ ?gb mac|twenty (claude|agents)|our fleet)\b`)

var describesTheTool = []string{"README.md", "CONTRIBUTING.md", "internal/README.md"}

// What it costs when this fails: a stranger reads the README as somebody's
// diary of their own machine, and not as what skein does for them.
func TestTheREADMEDescribesSkeinForAnyone(t *testing.T) {
	for _, f := range describesTheTool {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if m := personal.FindString(line); m != "" {
				t.Errorf("%s:%d: %q reads as one person's notes", f, i+1, m)
			}
		}
	}
}

// The phrasings above, planted and passed.
func TestThePersonalPhrasingGuardFindsWhatItLooksFor(t *testing.T) {
	for _, line := range []string{"the operator asked for it", "Twenty Claude Code agents ran", "on my Mac", "an 18 GB Mac", "the Mac mini", "The first user is a fleet"} {
		if !personal.MatchString(line) {
			t.Errorf("%q was let through", line)
		}
	}
	for _, line := range []string{"a project's agents", "operator decision 4", "my-project", "a 16 GB machine"} {
		if personal.MatchString(line) {
			t.Errorf("%q was refused", line)
		}
	}
}

// tomlBlock is every ```toml block in a markdown file.
var tomlBlock = regexp.MustCompile("(?s)```toml\n(.*?)```")

// The roster the README shows passes skein fleet check: an example that does not
// is the first thing a new user copies.
func TestTheREADMEsRosterPassesCheck(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	rosters := 0
	for _, m := range tomlBlock.FindAllSubmatch(b, -1) {
		if !strings.Contains(string(m[1]), "[agents]") {
			continue // a role's own file
		}
		rosters++
		if _, err := rostertree.ParseRoster("README.md", m[1]); err != nil {
			t.Errorf("the README's roster fails check: %v", err)
		}
	}
	if rosters == 0 {
		t.Fatal("the README shows no roster, so this checked nothing")
	}
}

// The Permissions section of docs/configuration.md, where the README's
// detail lives, names the rules a night run's setup adds for a lead whose team's run log
// is in another repo's main clone: its folder, git -C on it, and the
// brace a role card may ask for.
//
// What it costs when this fails: the lead stops at a permission prompt at
// every stand-down, with nobody there to answer, as it did in the second
// live trial.
func TestTheREADMENamesTheRulesALeadInAnotherRepoNeeds(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "\n## Permissions\n")
	if i < 0 {
		t.Fatal("docs/configuration.md has no Permissions section")
	}
	sec := s[i+1:]
	if j := strings.Index(sec[3:], "\n## "); j >= 0 {
		sec = sec[:j+3]
	}
	for _, want := range []string{"add_dirs = [", `"Bash(git -C `, `"Bash(git log @{u}..*)"`, "skein agent show"} {
		if !strings.Contains(sec, want) {
			t.Errorf("the Permissions section does not name %s", want)
		}
	}
}
