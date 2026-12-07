package cmd

// How long park waits for the fleet's turn in the Engine's worker (#3862):
// at the machine cap a round holds it past a minute, and a park says what
// it knows well before that.

import "time"

// parkLock is how long a park waits for the fleet's turn, 5 s or
// parkWithin if that is shorter: a round that ends within it lets the park
// through, and one that runs on is named in the refusal, well inside the
// 10 s a park may take.
func parkLock() time.Duration { return min(parkWithin, 5*time.Second) }
