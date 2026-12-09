package read

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Status says a rise as a person reads it, with the time left to the
// limit at that rate, and says nothing of one it did not read or that
// does not rise.
//
// What it costs when this fails: status prints a rate of 0, or a time left
// from a guess.
func TestStatusSaysARiseAndTheTimeLeftOnlyWhereItRises(t *testing.T) {
	t.Parallel()
	used := 240_000
	if got := riseText(&spec.ContextRise{PerMinute: 2000, Read: true}, &used, 300_000); got != ", rising 2,000 a minute, about 30m left" {
		t.Errorf("got %q", got)
	}
	if got := riseText(&spec.ContextRise{PerMinute: 500, Read: true}, &used, 300_000); got != ", rising 500 a minute, about 2h00m left" {
		t.Errorf("got %q", got)
	}
	if got := ContextText(&used, 300_000, &spec.ContextRise{PerMinute: 2000, Read: true}); got != "context 240,000 of 300,000, rising 2,000 a minute, about 30m left" {
		t.Errorf("got %q", got)
	}
	if got := ContextText(nil, 0, nil); got != "context unread" {
		t.Errorf("got %q", got)
	}
	for _, r := range []*spec.ContextRise{nil, {PerMinute: 2000}, {PerMinute: 0, Read: true}, {PerMinute: -10, Read: true}} {
		if got := riseText(r, &used, 300_000); got != "" {
			t.Errorf("%+v: got %q, want nothing", r, got)
		}
	}
}
