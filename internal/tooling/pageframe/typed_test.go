package pageframe

import (
	"slices"
	"strings"
	"testing"
)

// A typed line that a terminal breaks is one line, and a row, a line set in no
// further than a command's own, and one after a blank line begin a new one.
//
// What it costs when this fails: a frame passes with two answers read as one,
// or fails because the page and the terminal break a line at other words.
func TestATypedLineGoesOnWhereItIsSetIn(t *testing.T) {
	t.Parallel()
	got := typed(strings.Split(`$ skein agent start api-lead
  api-lead     queued: 6 of 6 are
               running.
  hub          started
  skein says more

                 after a gap
               name    a row
               one · two`, "\n"))
	want := []string{
		"$ skein agent start api-lead", "api-lead | queued: 6 of 6 are running.", "hub | started",
		"skein says more", "after a gap", "name | a row", "one · two",
	}
	if !slices.Equal(got, want) {
		t.Errorf("typed lines are\n%q, want\n%q", got, want)
	}
}
