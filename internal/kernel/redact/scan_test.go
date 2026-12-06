package redact

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// madeUp is a fixture of made-up secrets, built at run time so the source
// holds no string of a secret's shape: a GitHub token, an AWS key id and a
// password set in a config line, among plain words.
func madeUp() (text string, want []Hit) {
	pat := "ghp_" + strings.Repeat("Ab3", 12)
	aws := "AKIA" + strings.Repeat("Q", 16)
	pw := strings.Repeat("x7", 8)
	pre := "deploy with "
	mid := " then key id " + aws + " and password: "
	text = pre + pat + mid + pw + " done"
	return text, []Hit{
		{Rule: "github-pat", Offset: len(pre), Len: len(pat)},
		{Rule: "aws-access-token", Offset: len(pre) + len(pat) + len(" then key id "), Len: len(aws)},
		{Rule: "generic-api-key", Offset: len(pre) + len(pat) + len(mid), Len: len(pw)},
	}
}

// Scan on a fixture of made-up secrets names each one's rule, offset and
// length, in the order of the text, and the replacer, given the same text,
// takes out exactly those stretches: its output is unchanged by Scan, and
// is what marking each hit by its rule gives.
//
// What it costs when this fails: the secret detector reports a rule at the
// wrong place, or misses one the replacer takes out of the view and logs.
func TestScanFindsEachRuleAndOffset(t *testing.T) {
	t.Parallel()
	text, want := madeUp()
	got := Scan(text)
	if !slices.Equal(got, want) {
		t.Fatalf("Scan: %v, want %v", got, want)
	}
	var b strings.Builder
	at := 0
	for _, h := range got {
		b.WriteString(text[at:h.Offset] + "[redacted: " + h.Rule + "]")
		at = h.Offset + h.Len
	}
	b.WriteString(text[at:])
	if out := Shapes().String(text); out != b.String() {
		t.Errorf("the replacer's output:\n  %s\nwant, from Scan's hits:\n  %s", out, b.String())
	}
	if Scan("no secret here, a key: short") != nil {
		t.Error("a text with no secret has hits")
	}
}

// A Hit holds the rule's id and where the match is, and no field that could
// carry the matched text: its only string is the rule id.
//
// What it costs when this fails: a caller that asked only where a secret
// was is handed the secret, and writes it to a record.
func TestAHitHoldsNoText(t *testing.T) {
	t.Parallel()
	h := reflect.TypeFor[Hit]()
	var fields []string
	for f := range h.Fields() {
		fields = append(fields, f.Name+" "+f.Type.String())
	}
	want := []string{"Rule string", "Offset int", "Len int"}
	if !slices.Equal(fields, want) {
		t.Errorf("Hit's fields are %v, want only %v: no field may hold the matched text", fields, want)
	}
	text, _ := madeUp()
	for _, hit := range Scan(text) {
		if strings.Contains(hit.Rule, "Ab3") || strings.Contains(hit.Rule, "QQQQ") {
			t.Errorf("a hit's rule %q holds the secret", hit.Rule)
		}
	}
}
