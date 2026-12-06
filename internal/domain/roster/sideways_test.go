package roster

import "testing"

// A message to the sender's lead, or a lead above it, goes up; from a lead
// to anyone under it, down; to an agent under the same lead, to a sibling;
// anything else, another team's lead or two agents under nobody, goes
// outside. A name the roster does not hold, or a line that loops, is
// unknown, never outside.
//
// What it costs when this fails: builder-2's note to builder-3 is collected
// as sideways and its lead is told of every word two siblings swap, or a
// note to another team's lead slips by as a sibling's.
func TestSideways(t *testing.T) {
	r := New(map[string]string{
		"hub": "", "shop-lead": "hub", "web-lead": "hub",
		"builder-2": "shop-lead", "builder-3": "shop-lead", "web-builder": "web-lead",
		"steward": "",
	})
	for _, c := range []struct {
		from, to string
		want     Line
	}{
		{"builder-2", "shop-lead", Up},
		{"builder-2", "hub", Up},
		{"hub", "builder-2", Down},
		{"shop-lead", "builder-3", Down},
		{"builder-2", "builder-3", Sibling},
		{"shop-lead", "web-lead", Sibling},
		{"builder-2", "web-lead", Outside},
		{"builder-2", "web-builder", Outside},
		{"hub", "steward", Outside},
		{"builder-2", "nobody", Unknown},
		{"builder-2", "builder-2", Unknown},
	} {
		if got := r.Sideways(c.from, c.to); got != c.want {
			t.Errorf("%s to %s: %s, want %s", c.from, c.to, got, c.want)
		}
	}
	loop := New(map[string]string{"a": "b", "b": "a", "c": "a"})
	if got := loop.Sideways("c", "a"); got != Unknown {
		t.Errorf("a line that loops: %s, want unknown", got)
	}
}
