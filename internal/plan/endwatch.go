package plan

import (
	"fmt"
	"time"
)

// endPoll is how often EndWatch reads the lock again while it waits.
const endPoll = 20 * time.Millisecond

// EndWatch ends the watch that holds the lock at path, the way down does
// when launchd refuses it (#3606): a terminate to the pid the holder wrote,
// on which the watch ends with 0 (so launchd's KeepAlive leaves it ended),
// then up to wait for the lock to be let go. The lock held is what says the
// pid is the watch's: flock(2) is let go when its holder ends, so a held
// lock names a live holder. false when no watch holds it; an error when the
// holder named no pid or still holds it after wait.
func EndWatch(path string, wait time.Duration) (Watching, bool, error) {
	w, held, err := PeekWatch(path)
	if err != nil || !held {
		return w, false, err
	}
	if w.PID <= 0 {
		return w, true, fmt.Errorf("%s is held, and its holder wrote no pid", path)
	}
	if err := terminate(w.PID); err != nil {
		return w, true, fmt.Errorf("could not end pid %d, the watch holding %s: %w", w.PID, path, err)
	}
	for end := time.Now().Add(wait); ; {
		_, still, err := PeekWatch(path)
		if err != nil {
			return w, true, err
		}
		if !still {
			return w, true, nil
		}
		if time.Now().After(end) {
			return w, true, fmt.Errorf("pid %d still holds %s %s after its terminate", w.PID, path, wait)
		}
		time.Sleep(endPoll)
	}
}
