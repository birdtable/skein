package statusread

import "testing"

// What it costs when this fails: a machine whose Claude Code updated past
// what the release was proven on runs on, and only doctor, which nobody
// runs at night, says so.
func TestStatusSaysWhenClaudeIsNotAVersionItWasProvenOn(t *testing.T) {
	t.Parallel()
	tested := []string{"2.1.304", "2.1.312"}
	if got := driftLine("2.1.312", tested); got != "" {
		t.Errorf("a proven version: %q, want no line", got)
	}
	if got := driftLine("2.1.304", tested); got != "" {
		t.Errorf("an older version skein read: %q, want no line", got)
	}
	want := "the runtime 2.1.340 is not a version this skein was proven on (2.1.312); skein doctor says more"
	if got := driftLine("2.1.340", tested); got != want {
		t.Errorf("a newer version:\n got %q\nwant %q", got, want)
	}
	if got := driftLine("2.1.340", nil); got != "" {
		t.Errorf("a runtime with no tested list: %q, want no line", got)
	}
}
