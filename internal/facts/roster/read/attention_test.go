package read

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// attentionToml is a roster whose teams set the attention keys, each its
// own way, beside the keys the formation reads.
const attentionToml = `cap = 6

[teams.core]
share = 0.5
lead = "lead-a"
attention = { open = 5, mode = "warn" }
review_budget = "90m/day"
review_cap = 3

[teams.data]
share = 0.25
attention = { open = 2 }

[teams.proof]
share = 0.25
attention = { open = 1, mode = "refuse" }
review_budget = "6h/week"

[teams.quiet]
share = 0.1
`

// A team's attention parses with its count and mode, an unset mode is
// warn, refuse is kept, review_budget is a duration per day or week, and
// review_cap still reads as R4's count of open reviews, apart from
// review_budget. A team that sets none of them is absent, and a key of the
// wrong shape is a finding, left out, never read as a default.
//
// What it costs when this fails: a team that names no mode refuses starts
// at its fifth open item, or review_cap is lost and the cap stops counting
// open reviews.
func TestAttentionCfg(t *testing.T) {
	t.Parallel()
	got, finds, err := Attention("skein.toml", []byte(attentionToml))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the example: %v %v", err, finds)
	}
	p := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	three := 3
	want := map[string]TeamAttention{
		"core": {
			Attention:    &AttentionLimit{Open: 5, Mode: ModeWarn, At: p(6), ModeAt: p(6)},
			ReviewBudget: &ReviewBudget{Time: 90 * time.Minute, Per: PerDay, At: p(7)},
			ReviewCap:    &three, CapAt: p(8),
		},
		"data":  {Attention: &AttentionLimit{Open: 2, Mode: ModeWarn, At: p(12)}},
		"proof": {Attention: &AttentionLimit{Open: 1, Mode: "refuse", At: p(16), ModeAt: p(16)}, ReviewBudget: &ReviewBudget{Time: 6 * time.Hour, Per: PerWeek, At: p(17)}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the example:\n%s\nwant\n%s", show(got), show(want))
	}
	if a := got["data"].Attention; a == nil || a.Mode != ModeWarn || a.ModeAt != (Source{}) {
		t.Errorf("a mode left unset is warn, written nowhere: %+v", a)
	}

	for _, c := range []struct{ name, team, why string }{
		{"attention not a table", `attention = 5`, `teams.t.attention: a table such as { open = 5, mode = "warn" }`},
		{"no open", `attention = { mode = "warn" }`, "teams.t.attention: attention needs open"},
		{"open below 1", `attention = { open = 0 }`, "teams.t.attention: open is a count of items, 1 or more"},
		{"a mode not a word", `attention = { open = 2, mode = true }`, "teams.t.attention: mode is a word in quotes"},
		{"a key attention lacks", `attention = { open = 2, max = 4 }`, "teams.t.attention: attention holds open and mode, not max"},
		{"a bare duration", `review_budget = "90m"`, `teams.t.review_budget: "90m": a duration per day or per week`},
		{"a period skein lacks", `review_budget = "90m/month"`, `teams.t.review_budget: "90m/month": a duration per day or per week`},
		{"no duration", `review_budget = "lots/day"`, `teams.t.review_budget: "lots/day": "lots" is no duration`},
		{"a count for a budget", `review_budget = 90`, "teams.t.review_budget: a duration per day or per week"},
		{"a duration for a cap", `review_cap = "3"`, "teams.t.review_cap: a count of open reviews, 1 or more"},
		{"a cap of 0", `review_cap = 0`, "teams.t.review_cap: a count of open reviews, 1 or more"},
	} {
		got, finds, err := Attention("skein.toml", []byte("[teams.t]\nshare = 1.0\n"+c.team+"\n"))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if len(finds) != 1 || !strings.HasPrefix(finds[0].Text, c.why) || finds[0].At.Line != 3 {
			t.Errorf("%s: findings %+v, want one at line 3 starting %q", c.name, finds, c.why)
		}
		if len(got) != 0 {
			t.Errorf("%s: a key of the wrong shape was read: %s", c.name, show(got))
		}
	}
}

// show is a TeamAttention map with its pointers followed, for a failure.
func show(m map[string]TeamAttention) string {
	var b strings.Builder
	for _, k := range []string{"core", "data", "proof", "quiet", "t"} {
		ta, ok := m[k]
		if !ok {
			continue
		}
		b.WriteString(k + ":")
		if ta.Attention != nil {
			b.WriteString(" attention " + fmt.Sprintf("%+v", *ta.Attention))
		}
		if ta.ReviewBudget != nil {
			b.WriteString(" review_budget " + fmt.Sprintf("%+v", *ta.ReviewBudget))
		}
		if ta.ReviewCap != nil {
			b.WriteString(" review_cap " + fmt.Sprintf("%d at %+v", *ta.ReviewCap, ta.CapAt))
		}
		b.WriteString("\n")
	}
	return b.String()
}
