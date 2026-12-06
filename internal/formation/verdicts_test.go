package formation

import (
	"strings"
	"testing"
)

// The project decides what a verdict line looks
// like. Unset, the end-to-end verdict form is read; set, the project's rules
// replace it whole; verdicts = [] reads none. A rule that is no regular
// expression, has no ticket group, or names an outcome the index has no
// kind for fails check.
//
// What it costs when this fails: a fleet with its own proof of record has
// no outcome in the index, or a typo in a rule reads every line as none.
func TestTheVerdictRulesAreTheProjectsOrTheE2ERolesForm(t *testing.T) {
	f, err := Parse("skein.toml", []byte(top+roster))
	if err != nil {
		t.Fatal(err)
	}
	if r, set := f.VerdictRules(); set || r != nil {
		t.Errorf("unset: %v %v", r, set)
	}
	own := top + "\n[[verdicts]]\nmatch = 'QA passed (?P<ticket>\\S+)'\noutcome = \"proven\"\n" + roster
	if f, err = Parse("skein.toml", []byte(own)); err != nil {
		t.Fatal(err)
	}
	if r, set := f.VerdictRules(); !set || len(r) != 1 || r[0].Outcome != "proven" || !strings.HasPrefix(r[0].Match, "QA passed") {
		t.Errorf("the project's own: %v", r)
	}
	if f, err = Parse("skein.toml", []byte(top+"verdicts = []\n"+roster)); err != nil {
		t.Fatal(err)
	}
	if r, set := f.VerdictRules(); !set || len(r) != 0 {
		t.Errorf("verdicts = []: %v %v", r, set)
	}
	for bad, says := range map[string]string{
		"match = 'QA (passed'\noutcome = \"proven\"":          "not a regular expression",
		"match = 'QA passed \\S+'\noutcome = \"proven\"":      "no (?P<ticket>...) group",
		"match = 'QA (?P<ticket>\\S+)'\noutcome = \"merged\"": `outcome "merged" is not one of proven, failed_gate`,
	} {
		_, err := Parse("skein.toml", []byte(top+"\n[[verdicts]]\n"+bad+"\n"+roster))
		if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
