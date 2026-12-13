package cmd

import (
	"os"
	"time"
)

// watchPollVar names how often a watch reads the ledger and the roster for
// a change, as a duration: a test's binary that waits on a watch's rounds
// sets it short. Nothing skein starts sets it.
const watchPollVar = "SKEIN_WATCH_POLL"

// watchPollFloor is the shortest poll the variable sets, so a watch never
// spins on its reads.
const watchPollFloor = 10 * time.Millisecond

// watchPoll is how often a watch reads for a change: watchPollVar's
// duration, or statusPoll where it is unset, not a duration or below the
// floor.
func watchPoll() time.Duration {
	d, err := time.ParseDuration(os.Getenv(watchPollVar)) //nolint:forbidigo // a test's binary sets how often its watch polls; nothing skein starts sets it
	if err != nil || d < watchPollFloor {
		return statusPoll
	}
	return d
}
