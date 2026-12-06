package redact

import (
	"strings"
	"testing"

	kredact "github.com/birdtable/skein/internal/kernel/redact"
)

// madeUp is a text holding a token of each of three shipped shapes.
func madeUp() string {
	return "deploy with ghp_" + strings.Repeat("Ab3", 12) + " then key id AKIA" + strings.Repeat("Q", 16) +
		" and password: " + strings.Repeat("x7", 8) + " done"
}

// Apply gives the redacted text and the ids that fired, the shipped rules'
// and a project's, each once, and no stretch of what it took out; String
// over the shipped rules is what kredact.Shapes().String gives, on the same text.
//
// What it costs when this fails: a record of which rules fired carries the
// secret it fired on, or a project's own pattern lets its token through.
func TestSetApplyNamesTheRulesAndHoldsNoValue(t *testing.T) {
	t.Parallel()
	s, err := NewSet(Pattern{ID: "acme-ticket-key", Expr: `\bACME-KEY-[0-9]{6}\b`})
	if err != nil {
		t.Fatal(err)
	}
	text := madeUp()
	pat := "ghp_" + strings.Repeat("Ab3", 12)
	mine := "ACME-KEY-" + "123456"
	in := text + " and " + mine + " and again " + mine
	out, ids := s.Apply(in)
	if want := []string{"github-pat", "aws-access-token", "generic-api-key", "acme-ticket-key"}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("ids %v, want %v", ids, want)
	}
	for _, secret := range []string{pat, "AKIA" + strings.Repeat("Q", 16), strings.Repeat("x7", 8), mine} {
		if strings.Contains(out, secret) {
			t.Errorf("the text still holds %q", secret)
		}
		for _, id := range ids {
			if strings.Contains(id, secret) {
				t.Errorf("id %q holds the secret", id)
			}
		}
	}
	if out != s.String(in) {
		t.Errorf("Apply's text %q and String's differ", out)
	}
	if _, none := s.Apply("no secret here, a key: short"); none != nil {
		t.Errorf("ids for a text with no secret: %v", none)
	}
}

func TestSetWithNoProjectPatternsIsTheShippedRules(t *testing.T) {
	t.Parallel()
	s, err := NewSet()
	if err != nil {
		t.Fatal(err)
	}
	text := madeUp()
	if got, want := s.String(text), kredact.Shapes().String(text); got != want {
		t.Errorf("String %q, want the shipped rules' %q", got, want)
	}
}

func TestSetRefusesAPatternItCannotTake(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]Pattern{
		"no id":         {Expr: `x`},
		"a shipped id":  {ID: "github-pat", Expr: `x`},
		"a bad pattern": {ID: "mine", Expr: `(`},
		"a lost group":  {ID: "mine", Expr: `x`, Keep: 1},
	} {
		if _, err := NewSet(p); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, err := NewSet(Pattern{ID: "mine", Expr: `x`}, Pattern{ID: "mine", Expr: `y`}); err == nil {
		t.Error("a repeated id: taken")
	}
}
