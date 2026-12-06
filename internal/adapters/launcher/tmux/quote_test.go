package tmux

import (
	"strings"
	"testing"
)

// #3522: an error that names a command is no shell input: it prints the argv
// as Go quotes it, a newline as \n, and never refuses.
//
// What it costs when this fails: an error splits across two lines, the second
// reading as a command, or names no command at all.
func TestAnErrorNamesItsCommandAsGoQuotesIt(t *testing.T) {
	t.Parallel()
	err := &ExitError{Argv: []string{"tmux", "send-keys", "a\nb"}, Status: 1, Stderr: "no server"}
	if got, want := err.Error(), `["tmux" "send-keys" "a\nb"] exited 1: no server`; got != want || strings.Contains(got, "\n") {
		t.Errorf("%s\nwant %s", got, want)
	}
}
