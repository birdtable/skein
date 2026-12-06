package cmd

import "testing"

// #227: setup's headline pluralises its count and agrees its verb. It fails
// against the message that said "1 steps are yours".
func TestSetupCountsItsStepsInTheSingularAndThePlural(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{
		1: "the plugin is written; 1 step is yours",
		2: "the plugin is written; 2 steps are yours",
		3: "the plugin is written; 3 steps are yours",
	} {
		if got := stepsAreYours(n); got != want {
			t.Errorf("%d steps: %q, want %q", n, got, want)
		}
	}
}
