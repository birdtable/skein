package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
)

// send says a running agent's hook delivers its note only when the hook took
// it; a note still in the inbox once the wait is over is said to be held (#239).
//
// What it costs when this fails: send reports a delivery that never happened,
// and the agent sits on a note nobody knows it has not read.
func TestSendSaysAHeldNoteIsStillHeldAndADeliveredOneIsNot(t *testing.T) {
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	swap(t, &deliveredWithin, 300*time.Millisecond)
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder", inbox.Note{From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	if n, waited, err := stillHeld(envDirs(t), "acme", "builder"); n != 1 || !waited || err != nil {
		t.Errorf("a note nobody took: %d still held (waited %t, %v), want 1 after the wait", n, waited, err)
	}

	// The wait returns as soon as the note is taken, so a wide one costs
	// nothing and a loaded machine cannot end it before the take.
	deliveredWithin = 10 * time.Second
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, mark, _ := inbox.Held(envDirs(t), "acme", "builder")
		_ = inbox.TakeTo(t.Context(), envDirs(t), "acme", "builder", mark)
	}()
	if n, _, err := stillHeld(envDirs(t), "acme", "builder"); n != 0 || err != nil {
		t.Errorf("a note the hook took: %d still held (%v), want 0", n, err)
	}

	swap(t, &deliveredWithin, 0)
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder", inbox.Note{From: "hub", Text: "again"}); err != nil {
		t.Fatal(err)
	}
	// with no wait, the count is one read at once, and send does not say
	// the hook missed what it had no time to take
	if n, waited, err := stillHeld(envDirs(t), "acme", "builder"); n != 1 || waited || err != nil {
		t.Errorf("with no wait: %d held, waited %t, %v; want the 1 note, read at once and not waited for", n, waited, err)
	}
}
