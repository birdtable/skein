package rules

import (
	"reflect"
	"testing"
)

// check refuses a rule that denies nothing, a key written twice in one
// file, a mode that is neither closed nor open and rules.irreversble,
// suggesting rules.irreversible, since rules.* is a security class; a deny
// without its say only warns, naming the rule and what it denies. A team's
// own rule far from any name skein knows passes, and the same key in two
// files is two levels of one rule, not a duplicate.
//
// What it costs when this fails: a misspelt [rules.irreversible] gates
// nothing and check says nothing (R9), or a rule that holds no pattern
// reads as a gate that holds.
func TestCheck(t *testing.T) {
	t.Parallel()
	force := []string{"Bash(git push --force *)"}
	got := Check([]Rule{
		{Key: "force_push", File: "skein.toml", Line: 3, Deny: force, Say: "push to your own branch"},
		{Key: "irreversble", File: "skein.toml", Line: 7, Deny: []string{"Bash(make deploy*)"}, Say: "ask the lead"},
		{Key: "empty", File: "skein.toml", Line: 11, Say: "nothing"},
		{Key: "force_push", File: "skein.toml", Line: 14, Deny: force, Say: "again"},
		{Key: "loose", File: "kinds/builder.toml", Line: 2, Deny: force, Say: "no", Mode: "maybe"},
		{Key: "quiet", File: "kinds/builder.toml", Line: 5, Deny: force},
		{Key: "force_push", File: "agents/builder-2.toml", Line: 1, Deny: force, Say: "no", Mode: ModeOpen},
	})
	var texts []string
	for _, f := range got {
		texts = append(texts, f.String())
	}
	want := []string{
		`skein.toml:7: refused: rules.irreversble is no rule skein knows. Did you mean rules.irreversible?`,
		`skein.toml:11: refused: rules.empty denies nothing: give it deny = ["Bash(...)"], the patterns it holds`,
		`skein.toml:14: refused: rules.force_push is written twice in skein.toml, first at line 3: one table per rule`,
		`kinds/builder.toml:2: refused: rules.loose.mode: "maybe" is not a mode: it is closed or open`,
		`kinds/builder.toml:5: warning: rules.quiet has no say: a refusal by it names the rule and Bash(git push --force *), and not what to do instead`,
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("findings:\n got %q\nwant %q", texts, want)
	}
	if !Refused(got) {
		t.Error("refused nothing")
	}
	if warn := Check([]Rule{{Key: "quiet", File: "skein.toml", Line: 1, Deny: force}}); len(warn) != 1 || Refused(warn) {
		t.Errorf("a missing say alone: %v", warn)
	}
	if ok := Check([]Rule{{Key: "irreversible", File: "skein.toml", Line: 1, Deny: force, Say: "ask"}}); len(ok) != 0 {
		t.Errorf("rules.irreversible, spelt right: %v", ok)
	}
	if UnknownKey("rules") != Refuse || UnknownKey("model") != Warn {
		t.Errorf("classes: rules %v, model %v", UnknownKey("rules"), UnknownKey("model"))
	}
}
