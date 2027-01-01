package tui

import "testing"

// What an agent's text may carry and the app must not draw is taken out of a line: a title
// set, the screen cleared, the cursor moved home, a hyperlink, a bell, a carriage return, a C1
// control and a right-to-left override. Its words, newlines and tabs stay.
//
// What it costs when this fails: a run log's line sets the window's title, clears the screen or
// moves the cursor of the person reading it.
func TestCleanTakesOutEscapesAndControls(t *testing.T) {
	t.Parallel()
	hostile := "\x1b]0;owned\x07\x1b[2J\x1b[H\x1b]8;;https://example.com/x\x1b\\\a\r\u009b\u202e"
	if got, want := clean("hub:\t"+hostile+"reads\nthe "+hostile+"queue"), "hub:\treads\nthe queue"; got != want {
		t.Errorf("clean gave %q, want %q", got, want)
	}
}
