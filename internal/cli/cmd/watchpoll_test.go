package cmd

import (
	"testing"
	"time"
)

// SKEIN_WATCH_POLL sets how often a watch reads the ledger and the roster
// for a change, for a test's binary that waits on its rounds; unset, not a
// duration, or below the floor, the watch keeps statusPoll.
//
// What it costs when this fails: an acceptance case that waits on a
// watch's rounds waits out the 2 s poll two or three times, seconds of
// every run of it.
func TestAWatchPollIsSetByItsVariable(t *testing.T) { //nolint:paralleltest // serial: it sets the process's environment
	for _, c := range []struct {
		value string
		want  time.Duration
	}{
		{"", statusPoll},
		{"100ms", 100 * time.Millisecond},
		{"soon", statusPoll},
		{"1ms", statusPoll},
		{"-1s", statusPoll},
	} {
		t.Setenv(watchPollVar, c.value)
		if got := watchPoll(); got != c.want {
			t.Errorf("%s=%q: %s, want %s", watchPollVar, c.value, got, c.want)
		}
	}
}
