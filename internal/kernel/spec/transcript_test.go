package spec

import (
	"errors"
	"testing"
)

// #841: with nothing wired, each port says so by name rather than handing
// back a nil the view would read as no transcripts at all (R5), and a test's
// restore puts back what was there.
//
// What it costs when this fails: a binary that lost a wire line shows an
// empty fleet as read.
func TestAnUnwiredTranscriptPortIsNamed(t *testing.T) {
	defer RegisterTranscripts(nil)()
	defer RegisterSessionFiles(nil)()
	if _, err := WiredTranscripts(); !errors.Is(err, ErrNotRegistered) || err.Error() != "the transcript reader: "+ErrNotRegistered.Error() {
		t.Errorf("no reader wired: %v", err)
	}
	if _, err := WiredSessionFiles(); !errors.Is(err, ErrNotRegistered) || err.Error() != "the session files: "+ErrNotRegistered.Error() {
		t.Errorf("no session files wired: %v", err)
	}
}
