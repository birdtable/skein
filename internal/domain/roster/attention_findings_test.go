package roster

import (
	"reflect"
	"testing"
)

// A team's attention mode that is neither warn nor refuse is refused with
// the team and the pair named, at its line; warn and refuse pass.
//
// What it costs when this fails: mode = "stop" is read as warn, and a team
// the roster meant to stop at its open items only tells the lead.
func TestAttentionCfg(t *testing.T) {
	t.Parallel()
	got := AttentionFindings([]AttentionMode{
		{Team: "core", Mode: "warn", File: "skein.toml", Line: 6},
		{Team: "proof", Mode: "refuse", File: "skein.toml", Line: 16},
		{Team: "data", Mode: "stop", File: "skein.toml", Line: 12},
		{Team: "docs", Mode: "Warn", File: "skein.toml", Line: 20},
	})
	want := []BudgetFinding{
		{Key: "teams.data.attention", File: "skein.toml", Line: 12, Text: `teams.data.attention.mode: "stop" is not a mode: it is warn or refuse`},
		{Key: "teams.docs.attention", File: "skein.toml", Line: 20, Text: `teams.docs.attention.mode: "Warn" is not a mode: it is warn or refuse`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n%v\nwant\n%v", got, want)
	}
	if got[0].String() != "skein.toml:12: "+want[0].Text {
		t.Errorf("a finding names its file and line: %s", got[0])
	}
}
