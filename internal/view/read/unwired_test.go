package read

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A binary that wired no transcript reader reads nothing, and says
// why, rather than answering as if the machine held no transcripts: a read
// is the port's error, a message's text unread, and Default refuses.
//
// What it costs when this fails: a lost wire line shows the fleet as idle
// with no history, read.
func TestNoReaderWiredIsUnreadNeverEmpty(t *testing.T) {
	defer spec.RegisterTranscripts(nil)()
	defer spec.RegisterSessionFiles(nil)()
	c := &wiredCache{}
	if f, err := c.Read("/x/s.jsonl"); f != nil || !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("a read with no reader: %v, %v", f, err)
	}
	if _, _, err := tailOf("/x/s.jsonl", false); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("a tail with no reader: %v", err)
	}
	if _, ok := sentText(&spec.TranscriptFile{}, spec.TranscriptSent{Key: "k"}); ok {
		t.Error("a send's text read with no reader")
	}
	if _, ok := receivedText(&spec.TranscriptFile{}, spec.TranscriptReceived{Key: "k"}); ok {
		t.Error("an arrival's text read with no reader")
	}
	if _, err := readRecords(context.Background(), "/x"); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("records with no session files: %v", err)
	}
	if _, err := Default(paths.Dirs{Home: t.TempDir(), State: t.TempDir(), Config: t.TempDir()}, MachineFiles{}); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("Default with no session files: %v", err)
	}
}
