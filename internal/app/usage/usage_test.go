package usage

import (
	"context"
	"errors"
	"testing"
)

// usage and usage --resources answer that they are not built, as a
// typed value naming the command, with no report: never
// an empty one a command would print as "nothing used".
//
// What it costs when this fails: skein usage prints an empty table and
// exits 0, and a person reads it as no tokens spent.
func TestUsageAndResourcesSayTheyAreNotBuilt(t *testing.T) {
	for want, ask := range map[string]func(context.Context) (Report, error){
		"usage":             Usage,
		"usage --resources": Resources,
	} {
		rep, err := ask(context.Background())
		var nb *NotBuiltError
		if !errors.As(err, &nb) || nb.Command != want || len(rep.Rows) != 0 {
			t.Errorf("%s: %+v, %v", want, rep, err)
		}
		if got := err.Error(); got != want+" is not built" {
			t.Errorf("%s: %q", want, got)
		}
	}
}

// A budget that could not be read says so and why, never 0; one read
// at 0 is 0.
//
// What it costs when this fails: a budget nobody read reads as spent.
func TestABudgetThatCouldNotBeReadIsUnreadNeverZero(t *testing.T) {
	if got := (Budget{Unread: "no transcript"}).String(); got != "unread (no transcript)" {
		t.Errorf("unread: %q", got)
	}
	if got := (Budget{}).String(); got != "0" {
		t.Errorf("read at 0: %q", got)
	}
}
