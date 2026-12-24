// Package hourshare is the rule on an agent's calls of the forge's program:
// every fleet on a machine shares one quota an hour, so a call
// that asks again and again until something changes is refused outright,
// and so is any call past the agent's share of the hour. It reads nothing:
// the caller hands it what the call asks and how many the agent has made.
package hourshare

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The reasons a call is refused, as the ledger records them.
const (
	// Poll is a call that watches: it would ask the forge again and again.
	Poll = "forge-poll"
	// Share is a call past the agent's share of the hour.
	Share = "forge-share"
	// Creates is a call that makes something, with no turn soon among those of every
	// fleet on the machine: the forge limits what a login makes on its own.
	Creates = "forge-creates"
)

// Window is the stretch an agent's calls are counted over: the forge's
// quotas are an hour's.
const Window = time.Hour

// A Verdict is whether a call goes ahead: Code is "" for one that does,
// and Poll, Share or Creates for one refused, with Why in words for the agent.
type Verdict struct{ Code, Why string }

// Of is the verdict on c, an agent's call, when the agent made used calls
// in the last hour and share is its bound, 0 for none; next is when its
// next call goes through, zero where that is not known. A count that could
// not be read is no count: the caller passes used < 0 and only a watch is
// refused (R9).
func Of(c spec.ForgeCall, used, share int, next time.Time) Verdict {
	switch {
	case c.Watch:
		return Verdict{Poll, "it watches, asking the forge again and again, and every fleet here shares one quota an hour: to wait for CI runs, " +
			names.Tool + " " + names.CIWait + " <owner/repo> <run-id>…; anything else, read it once, and again when you next need it"}
	case share > 0 && used >= share:
		wait := "wait"
		if !next.IsZero() {
			wait = "its next one goes through at " + next.Local().Format("15:04") + ": wait until then"
		}
		return Verdict{Share, fmt.Sprintf("this agent made %d calls of the forge in the last hour, its share ([forge] share in machine.toml is %d), and every fleet here shares one quota an hour; %s, or ask your lead", used, share, wait)}
	}
	return Verdict{}
}
