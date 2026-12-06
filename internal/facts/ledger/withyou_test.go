package ledger

import (
	"testing"
	"time"
)

// The ledger counts, per agent, the parks and stops refused, the notes
// held and the minutes they waited, so the window can be tuned from data.
//
// What it costs when this fails: the 30m default stays a guess.
func TestTheLedgerCountsWhatTheWindowHeldPerAgent(t *testing.T) {
	at := time.Date(2026, 10, 28, 11, 0, 0, 0, time.UTC)
	lines := []Line{
		WithYouLine(at, "acme", "designer", WithYouPark, "with you since 10:52Z until 11:22Z", "hub"),
		WithYouLine(at, "acme", "designer", WithYouPark, "with you", "hub"),
		WithYouLine(at, "acme", "designer", WithYouStop, "with you", "hub"),
		WithYouLine(at, "acme", "designer", HeldNote+" msg-1", "with you", "lead"),
		ReleasedLine(at, "acme", "designer", "msg-1", 22*time.Minute),
		WithYouLine(at, "acme", "builder-2", WithYouPark, "with you", "hub"),
		WithYouLine(at, "acme", "builder-2", ReachedNote+" from uds:/tmp/9.sock", "with you", "uds:/tmp/9.sock"),
		{Agent: "builder-2", Action: Sent},
	}
	got := WithYouCounts(lines)
	if want := (WithYouCount{Parks: 2, Stops: 1, Notes: 1, Minutes: 22}); got["designer"] != want {
		t.Errorf("designer: %+v, want %+v", got["designer"], want)
	}
	if want := (WithYouCount{Parks: 1, Unheld: 1}); got["builder-2"] != want {
		t.Errorf("builder-2: %+v, want %+v", got["builder-2"], want)
	}
}
