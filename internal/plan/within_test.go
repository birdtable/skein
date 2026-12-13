package plan

import "testing"

// A replanned up is handed on only where each action that acts is one the
// plan shown named, the same in what it does: a plain start that comes back
// fresh, as a resume, on another account or past the limit is not.
//
// What it costs when this fails: up applies a start other than the one the
// person saw (R1), as a fresh session in place of a resumed conversation.
func TestAReplanHandsOnlyWhatThePlanShowed(t *testing.T) {
	t.Parallel()
	start := Action{Do: Start, Agent: "builder", Kind: "builder", Reason: "declared, not running"}
	shown := Plan{Actions: []Action{start, {Do: Start, Agent: "lead", Kind: "lead"}}}
	with := func(f func(a *Action)) Plan {
		a := start
		f(&a)
		return Plan{Actions: []Action{a, {Do: Leave, Agent: "lead", Kind: "lead"}}}
	}
	for name, c := range map[string]struct {
		next Plan
		want bool
	}{
		"what a round left":    {with(func(a *Action) { a.Reason = "other words" }), true},
		"fresh":                {with(func(a *Action) { a.Fresh = true }), false},
		"a resume":             {with(func(a *Action) { a.Do, a.Then = Restart, Resume }), false},
		"another account":      {with(func(a *Action) { a.AccountPin = "two" }), false},
		"past the limit":       {with(func(a *Action) { a.PastLimit = true }), false},
		"another agent":        {with(func(a *Action) { a.Agent = "e2e" }), false},
		"the same start twice": {Plan{Actions: []Action{start, start}}, false},
	} {
		if got := c.next.Within(shown); got != c.want {
			t.Errorf("%s: Within is %v, want %v", name, got, c.want)
		}
	}
}
