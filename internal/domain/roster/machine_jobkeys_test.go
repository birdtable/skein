package roster

import (
	"strings"
	"testing"
)

// A job's own, quick and quick_except are read by the names the constants
// give, and an entry that is no Bash(...) rule, or a quick_except with no quick,
// is refused naming its key.
//
// What it costs when this fails: a rename leaves the notices naming a key
// skein does not read, or a rule that matches nothing is taken and a gate
// waits behind its own wrapper.
func TestAJobsSlotRulesAreReadAndChecked(t *testing.T) {
	t.Parallel()
	rule := func(key string) string { return key + " = [\"Bash(npm run " + key + " *)\"]\n" }
	c, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\n"+rule(KeyOwn)+rule(KeyQuick)+rule(KeyQuickExcept)))
	if err != nil {
		t.Fatal(err)
	}
	j := c.Jobs["t"]
	for key, got := range map[string][]string{KeyOwn: j.Own, KeyQuick: j.Quick, KeyQuickExcept: j.QuickExcept} {
		if len(got) != 1 || got[0] != "Bash(npm run "+key+" *)" {
			t.Errorf("%s was read as %q", key, got)
		}
	}
	if len(c.Unknown) != 0 {
		t.Errorf("warned of %+v", c.Unknown)
	}
	for body, want := range map[string]string{
		KeyOwn + " = [\"npm run gates\"]\n":                    "jobs.t." + KeyOwn + ": \"npm run gates\" is not a Bash(...) rule",
		KeyQuick + " = [\"Bash()\"]\n":                         "jobs.t." + KeyQuick + ": \"Bash()\" holds no command",
		rule(KeyQuick) + KeyQuickExcept + " = [\"bash(x)\"]\n": "jobs.t." + KeyQuickExcept + ": \"bash(x)\" is not a Bash(...) rule",
		KeyQuickExcept + " = [\"Bash(x)\"]\n":                  "jobs.t: " + KeyQuickExcept + " leaves out of " + KeyQuick,
	} {
		if _, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\n"+body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// quick_packages is read for this release, and said at its line with the keys
// that take its place, beside a key skein does not know.
//
// What it costs when this fails: a machine.toml that worked stops every job
// on an update, or the key goes a release later with no word before it.
func TestQuickPackagesIsReadAndSaidToGo(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"alone":              "[jobs.tests]\nslots = 1\nquick_packages = 3\n",
		"with a wrong key":   "[jobs.tests]\nslots = 1\nquick_packages = 3\nexcepts = [\"Bash(x)\"]\n",
		"in an inline table": "[jobs]\n\ntests = { slots = 1, quick_packages = 3 }\n",
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c.Jobs["tests"].QuickPackages != 3 {
			t.Errorf("%s: read as %+v", name, c.Jobs["tests"])
		}
		said := 0
		for _, u := range c.Unknown {
			if u.Line == 3 && strings.HasPrefix(u.Msg, "jobs.tests.quick_packages is still read, and refused from v0.7") &&
				strings.Contains(u.Msg, KeyQuick+",") && strings.Contains(u.Msg, KeyQuickExcept) {
				said++
			}
		}
		if said != 1 {
			t.Errorf("%s: said %d times in %+v", name, said, c.Unknown)
		}
	}
	if c, err := parseMachine("machine.toml", []byte("# quick_packages went\n[jobs.t]\nslots = 1\n")); err != nil || len(c.Unknown) != 0 {
		t.Errorf("a comment that names it: %+v %v", c.Unknown, err)
	}
}
