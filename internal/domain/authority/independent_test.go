package authority

import "testing"

// #1883 (ruling 46): a level that asks for an independent
// check is not satisfied by a check from the agent that built the item,
// even one it makes in another role; another agent's check satisfies it,
// whatever that agent's role. A party with no agent, or one the roster could
// not place, satisfies nothing. A level that asks for no check refuses none.
//
// What it costs when this fails: an agent checks its own work, and the
// level reports it as independently checked.
func TestIndependentCheck(t *testing.T) {
	t.Parallel()
	asks := Required(Level{IndependentCheck: true}, Context{})
	ann := Party{"ann", "builder", true}
	for _, c := range []struct {
		name           string
		r              Requirement
		check, builder Party
		want           bool
	}{
		{"the builder checks its own item", asks, ann, ann, false},
		{"the same agent in another role", asks, Party{"ann", "steward", true}, ann, false},
		{"another agent in the same role", asks, Party{"bo", "builder", true}, ann, true},
		{"another agent in another role", asks, Party{"bo", "steward", true}, ann, true},
		{"no check", asks, Party{}, ann, false},
		{"a checker with no agent", asks, Party{Role: "steward", Known: true}, ann, false},
		{"no builder named", asks, ann, Party{Known: true}, false},
		{"a checker the roster cannot place", asks, Party{"bo", "ghost", false}, ann, false},
		{"a builder the roster cannot place", asks, Party{"bo", "steward", true}, Party{"ann", "ghost", false}, false},
		{"the base level, the builder's own check", Required(Level{Base: true}, Context{}), ann, ann, false},
		{"a level that asks for none", Required(Level{}, Context{}), ann, ann, true},
	} {
		if got := c.r.Satisfied(c.check, c.builder); got != c.want {
			t.Errorf("%s: %t, want %t", c.name, got, c.want)
		}
	}
}
