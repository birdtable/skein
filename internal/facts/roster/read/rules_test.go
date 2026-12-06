package read

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// [rules.force_push], three patterns and a reason, is read with its lines
// at project, kind and agent level, each file as its level shows it, and
// beside it a rule with a condition that fails open; nothing is a finding.
//
// What it costs when this fails: a refusal cannot say which rule made it or
// what to do instead, or a kind's or an agent's rules are not read at all
// and their calls go through.
func TestRules(t *testing.T) {
	src, err := os.ReadFile("testdata/rules.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ level, show string }{
		{Project, "skein.toml"},
		{Kind, "kinds/builder.toml"},
		{Agent, "agents/builder-2.toml"},
	} {
		rules, finds, err := Rules(c.level, c.show, src)
		if err != nil {
			t.Errorf("%s: %v", c.level, err)
			continue
		}
		at := func(line int) Source { return Source{Level: c.level, File: c.show, Line: line} }
		want := []Rule{{
			Key: "force_push", At: at(4),
			Deny: []string{"Bash(git push --force *)", "Bash(git push -f *)", "Bash(git push --force-with-lease *)"},
			Say:  "Push a new commit instead; a force push rewrites what others have pulled.",
			Mode: ModeClosed, Sources: map[string]Source{KeyDeny: at(5), KeySay: at(10)},
		}, {
			Key: "deploy_off_hours", At: at(12),
			Deny: []string{"Bash(make deploy *)"}, Say: "Deploy in the morning, with the hub watching.",
			When: "hour >= 18", Mode: ModeOpen,
			Sources: map[string]Source{KeyDeny: at(13), KeySay: at(14), KeyWhen: at(15), KeyMode: at(16)},
		}}
		if !reflect.DeepEqual(rules, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.level, rules, want)
		}
		if len(finds) != 0 {
			t.Errorf("%s: findings %v", c.level, finds)
		}
	}
	if _, _, err := Rules("machine", "machine.toml", src); err == nil || !strings.Contains(err.Error(), "project, kind, agent") {
		t.Errorf("a level rules are not read at: %v", err)
	}
}

// What a rule cannot hold is a finding at its line, and a rule left with no
// deny is not read; a roster with no rules reads none; a file TOML cannot
// parse is an error naming its line.
func TestRulesFindings(t *testing.T) {
	src := `[rules.a]
deny = ["Bash(rm -rf *)"]
sya = "typo"

[rules.b]
deny = ["git push --force"]

[rules.c]
deny = ["Edit(docs/**)"]
mode = "loud"

[rules.d]
say = "nothing denied"
`
	rules, finds, err := Rules(Kind, "kinds/builder.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 2 || rules[0].Key != "a" || rules[1].Key != "c" || rules[1].Mode != ModeClosed {
		t.Errorf("rules %+v, want a and c, c closed", rules)
	}
	want := []string{
		"kinds/builder.toml:3: rules.a.sya: a rule holds no key sya; its keys are deny, say, when, mode. Did you mean say?",
		`kinds/builder.toml:5: rules.b denies nothing: give it deny = ["Bash(...)"], the patterns it holds`,
		`kinds/builder.toml:6: rules.b.deny: "git push --force" is no tool pattern: write the tool and what it applies to, such as "Bash(git push --force *)"`,
		`kinds/builder.toml:10: rules.c.mode: "closed" or "open"`,
		`kinds/builder.toml:12: rules.d denies nothing: give it deny = ["Bash(...)"], the patterns it holds`,
	}
	var got []string
	for _, f := range finds {
		got = append(got, f.String())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if rules, finds, err := Rules(Project, "skein.toml", []byte("name = \"acme\"\n")); rules != nil || finds != nil || err != nil {
		t.Errorf("no rules: %v %v %v", rules, finds, err)
	}
	if _, _, err := Rules(Agent, "agents/hub.toml", []byte("[rules.a]\ndeny = [\n")); err == nil || !strings.HasPrefix(err.Error(), "agents/hub.toml:") {
		t.Errorf("a broken file: %v", err)
	}
}
