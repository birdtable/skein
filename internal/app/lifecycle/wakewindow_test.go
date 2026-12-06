package lifecycle

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

func agentNote(sec int) WakeNote {
	return WakeNote{At: t0.Add(time.Duration(sec) * time.Second)}
}

// Three notes in 10 s are one wake, 20 s after the first, and not before.
//
// What it costs when this fails: five notes cost five turns at full context.
func TestWakeWindowThreeNotesInTenSecondsAreOneWakeTwentySecondsAfterTheFirst(t *testing.T) {
	notes := []WakeNote{agentNote(0), agentNote(4), agentNote(10)}
	if wake, due := WakeWindow(notes, DefaultWakeWindow, t0.Add(10*time.Second)); wake || !due.Equal(t0.Add(20*time.Second)) {
		t.Fatalf("at 10 s: wake %v, due %v", wake, due)
	}
	if wake, _ := WakeWindow(notes, DefaultWakeWindow, t0.Add(20*time.Second)); !wake {
		t.Fatal("at 20 s the three notes did not wake")
	}
}

// An urgent note wakes at once, and the notes behind it come with it.
//
// What it costs when this fails: a wind-down order waits behind a window.
func TestWakeWindowAnUrgentNoteWakesAtOnce(t *testing.T) {
	notes := []WakeNote{agentNote(0), {At: t0.Add(2 * time.Second), Urgent: true}}
	if wake, _ := WakeWindow(notes, DefaultWakeWindow, t0.Add(3*time.Second)); !wake {
		t.Error("a note from skein waited")
	}
	person := []WakeNote{agentNote(0), {At: t0.Add(2 * time.Second), Urgent: true}}
	if wake, _ := WakeWindow(person, DefaultWakeWindow, t0.Add(3*time.Second)); !wake {
		t.Error("a person's note waited")
	}
}

// With wake_window 0 each note wakes, and no notes wake nothing.
func TestWakeWindowZeroWakesPerNote(t *testing.T) {
	if wake, _ := WakeWindow([]WakeNote{agentNote(0)}, 0, t0); !wake {
		t.Error("wake_window 0 held a note")
	}
	if wake, _ := WakeWindow(nil, 0, t0); wake {
		t.Error("no notes woke")
	}
}
