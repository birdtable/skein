package root

import (
	"os"
	"testing"
)

// A pipe takes no colour, whatever CLICOLOR_FORCE says, and NO_COLOR is the
// name that takes colour off and is not overruled.
//
// What it costs when this fails: a script that captures skein's output reads
// escape codes between the words, or a person's NO_COLOR does nothing.
func TestColourIsForATerminalAloneAndNeverUnderNoColor(t *testing.T) { //nolint:paralleltest // sets the environment and swaps the process's streams
	pictureTerminal(t) // sets CLICOLOR_FORCE=1 and clears NO_COLOR and CI
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	so, se := os.Stdout, os.Stderr //nolint:forbidigo // terminal reads the process's streams, here two pipes
	os.Stdout, os.Stderr = w, w    //nolint:forbidigo // as above
	got := terminal()
	os.Stdout, os.Stderr = so, se //nolint:forbidigo // as above
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if got.Colour || got.ErrColour {
		t.Errorf("a pipe under CLICOLOR_FORCE=1 takes colour: stdout %v, stderr %v", got.Colour, got.ErrColour)
	}
	if rules := colourEnv(); rules.NoColour != "NO_COLOR" || rules.ForceWins {
		t.Errorf("NO_COLOR does not have the last word: %+v", rules)
	}
}
