package loop

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// nudgeIdle hands the notes held for each running idle agent to its hook,
// and says each nudge as a line. running is each live agent's state, and
// withYou names why an agent is with a person now, "" when it is not: a
// focused agent is left alone. A send made while a round held the fleet's
// turn posts its note and leaves; this is the delivery it leaves to the
// round's end, outside the turn. An agent is nudged once
// for each count of notes it holds; said keeps that count.
func nudgeIdle(ctx context.Context, dirs paths.Dirs, project string, running map[string]string, said map[string]int, withYou func(string) string) []string {
	in, err := spec.WiredInbox()
	if err != nil {
		return nil
	}
	nudger, ok := in.(spec.InboxNudger)
	if !ok {
		return nil
	}
	var out []string
	for name, st := range running {
		if st != string(contract.Idle) || withYou(name) != "" {
			continue
		}
		n, err := in.Pending(dirs.State, project, name)
		if err != nil || n == 0 {
			delete(said, name)
			continue
		}
		if said[name] == n {
			continue
		}
		if err := nudger.Nudge(ctx, dirs.State, project, name); err != nil {
			out = append(out, fmt.Sprintf("could not nudge %s's inbox: %v", name, err))
			continue
		}
		said[name] = n
		out = append(out, fmt.Sprintf("%s runs idle with %d held: its hook was nudged to deliver them", name, n))
	}
	return out
}
