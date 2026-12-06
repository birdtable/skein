package roster

import (
	"strings"
	"testing"
)

// claudeTools are tools a runtime has, as its caller hands them in.
func claudeTools() []string { return []string{"Bash", "Read", "Grep", "Glob", "Edit", "Write"} }

// check takes the default [rules.redact] and an MCP glob; it refuses a
// pattern that does not compile, one that matches the empty string, a
// pattern with no name or a name taken, and a tool no runtime has, each
// naming the offending pattern or tool at its line, and compiles only the
// patterns it took.
//
// What it costs when this fails: a pattern that clears between every
// character, or never compiles, is found when a call's output is cleared
// on a machine nobody is at, not when check reads the roster.
func TestRedactKey(t *testing.T) {
	t.Parallel()
	if got, finds := CompileRedact(DefaultRedact(), claudeTools()); len(finds) != 0 || len(got) != 0 {
		t.Errorf("the default: %v %v", got, finds)
	}
	r := Redact{Tools: []string{"Bash", "mcp__*", "Shell"}, File: "skein.toml", Line: 20, Patterns: []RedactPattern{
		{Name: "acme-token", Expr: `acme_[A-Za-z0-9]{32}`, File: "skein.toml", Line: 22},
		{Name: "bad", Expr: `acme_(`, File: "skein.toml", Line: 23},
		{Name: "empty", Expr: `x*`, File: "skein.toml", Line: 24},
		{Expr: `card_[0-9]{16}`, File: "skein.toml", Line: 25},
		{Name: "acme-token", Expr: `tok_[0-9]+`, File: "skein.toml", Line: 26},
	}}
	got, finds := CompileRedact(r, claudeTools())
	want := []string{
		`skein.toml:20: rules.redact.tools names "Shell", a tool no runtime of the project has`,
		"skein.toml:23: rules.redact.patterns bad does not compile: error parsing regexp: missing closing )",
		`skein.toml:24: rules.redact.patterns empty, "x*", matches the empty string`,
		"skein.toml:25: rules.redact.patterns pattern 4 has no name",
		"skein.toml:26: rules.redact.patterns acme-token is a name an earlier pattern took",
	}
	if len(finds) != len(want) {
		t.Fatalf("%d findings, want %d: %v", len(finds), len(want), finds)
	}
	for i, w := range want {
		if !strings.HasPrefix(finds[i].String(), w) {
			t.Errorf("finding %d:\n got %s\nwant %s...", i+1, finds[i], w)
		}
	}
	if len(got) != 1 || got[0].Name != "acme-token" || !got[0].Re.MatchString("acme_"+strings.Repeat("a", 32)) {
		t.Errorf("compiled: %+v", got)
	}
}

// [rules.redact] is a proposed key of the project, with its default, and
// the key table's first.
//
// What it costs when this fails: the key table says nothing of a key
// check reads, or says it acts when it does not.
func TestRedactKeyIsProposed(t *testing.T) {
	t.Parallel()
	ks := ProposedKeys()
	if len(ks) == 0 || ks[0].Name != RedactKey || !ks[0].Proposed || ks[0].Levels != "project" || !strings.Contains(ks[0].Default, `"Bash", "Read", "Grep"`) {
		t.Errorf("proposed keys: %+v", ks)
	}
}
