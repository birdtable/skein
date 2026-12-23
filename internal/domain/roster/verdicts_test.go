package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// [[verdicts]] is no longer a key: nothing reads it. A roster that still
// sets it, as an array of tables or as an empty list, is refused by name
// at its line and told to delete it; one without it parses.
//
// What it costs when this fails: a roster keeps rules that read as if they
// decide something, and nothing ever reads them.
func TestARosterSettingVerdictsIsRefusedAndToldToDeleteIt(t *testing.T) {
	t.Parallel()
	if _, err := rostertree.ParseRoster("skein.toml", []byte(top+rosterAgents)); err != nil {
		t.Fatalf("a roster without verdicts: %v", err)
	}
	for name, set := range map[string]string{
		"an array of tables": "\n[[verdicts]]\nmatch = 'QA passed (?P<ticket>\\S+)'\noutcome = \"proven\"\n",
		"an empty list":      "verdicts = []\n",
	} {
		_, err := rostertree.ParseRoster("skein.toml", []byte(top+set+rosterAgents))
		if err == nil || !strings.Contains(err.Error(), "verdicts is no longer a key") || !strings.Contains(err.Error(), "delete it") || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

const top = "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"
const rosterAgents = "\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"
