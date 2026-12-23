package ui

import (
	"os"
	"strings"
	"testing"
)

// Warnings that say the same of several agents, or of several files, are one
// line with how many and which, in the first one's place; any other stays.
//
// What it costs when this fails: a fleet of 28 prints one warning 28 times,
// and the line a person needs is under them.
func TestRepeatedWarningsFoldToOneLine(t *testing.T) {
	t.Parallel()
	got := Fold([]string{
		"hub runs in bypassPermissions: hub's allow rules have no effect",
		"machine.toml has no [notify] ntfy",
		"builder-2 runs in bypassPermissions: builder-2's allow rules have no effect",
		"kinds/lead.toml:4: the [rules] table is another kind's",
		"kinds/builder.toml:9: the [rules] table is another kind's",
		"the Engine does not answer on its socket",
		"the Engine does not answer on its socket",
	})
	want := []string{
		"hub runs in bypassPermissions: hub's allow rules have no effect (2 times: hub, builder-2)",
		"machine.toml has no [notify] ntfy",
		"kinds/lead.toml:4: the [rules] table is another kind's (2 times: kinds/lead.toml:4, kinds/builder.toml:9)",
		"the Engine does not answer on its socket (2 times)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("folded to:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A fold of many names the first five and counts the rest.
func TestAFoldOfManyNamesFiveAndCountsTheRest(t *testing.T) {
	t.Parallel()
	var lines []string
	for _, n := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"} {
		lines = append(lines, n+" did not start")
	}
	if got := Fold(lines); len(got) != 1 || got[0] != "a1 did not start (7 times: a1, a2, a3, a4, a5 and 2 more)" {
		t.Errorf("folded to %q", got)
	}
}

// In a run that folds, a warning said again waits for the run's end, which
// says how often and of whom; one said once is printed as it comes, and a
// run that does not fold prints each.
func TestARunSaysARepeatedWarningOnce(t *testing.T) { //nolint:paralleltest // swaps the session and the run's fold
	plainStreams(t)
	say := func() {
		Warn("%s does not answer", "hub")
		Warn("%s does not answer", "builder-2")
		Warn("%s does not answer", "hub")
		Warn("the disk is low")
	}
	if got := capture(t, &os.Stderr, say); strings.Count(got, "does not answer") != 3 { //nolint:forbidigo // the stream Warn writes to
		t.Errorf("a run that does not fold printed:\n%s", got)
	}
	got := capture(t, &os.Stderr, func() { //nolint:forbidigo // the stream Warn writes to
		end := FoldWarnings()
		say()
		end()
	})
	want := "warning: hub does not answer\nwarning: the disk is low\nwarning: 2 more like \"hub does not answer\": builder-2\n"
	if got != want {
		t.Errorf("a run that folds printed:\n%s\nwant:\n%s", got, want)
	}
}
