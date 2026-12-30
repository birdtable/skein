package observe

import (
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A MachineLauncher is a machine's launcher as an observation asks it for
// its sessions. List is nil for a launcher that cannot list every session
// (it is not a spec.AllLister), which reads as unread, never as holding
// none.
type MachineLauncher struct {
	Machine string
	List    spec.AllLister
}

// A MachineAgent is a roster agent and the machine that hosts it.
type MachineAgent struct{ Machine, Agent string }

// A Placed is a session a machine's launcher holds.
type Placed struct {
	Machine string
	spec.Labelled
}

// MachinesObserved is every machine's sessions in one set, merged by
// machine, and what could not be read (R5).
type MachinesObserved struct {
	// Sessions are the sessions of every machine that answered, in
	// machine order, then by handle key.
	Sessions []Placed
	// Unread is each machine that did not answer, with why.
	Unread map[string]string
	// Unknown is each agent hosted on a machine in Unread, with that
	// machine's reason: unknown, not absent and not idle.
	Unknown map[string]string
}

// Machines asks each machine's launcher for its sessions and merges the
// answers by machine. A machine that cannot be reached contributes no
// sessions and is named in Unread; each of agents it hosts is Unknown. One
// machine's failure never changes another's answer.
func Machines(ctx context.Context, launchers []MachineLauncher, agents []MachineAgent) MachinesObserved {
	out := MachinesObserved{Unread: map[string]string{}, Unknown: map[string]string{}}
	for _, l := range launchers {
		if l.List == nil {
			out.Unread[l.Machine] = "its launcher cannot list every session"
			continue
		}
		all, err := l.List.ListAll(ctx)
		if err != nil {
			out.Unread[l.Machine] = err.Error()
			continue
		}
		for _, s := range all {
			out.Sessions = append(out.Sessions, Placed{Machine: l.Machine, Labelled: s})
		}
	}
	slices.SortStableFunc(out.Sessions, func(a, b Placed) int {
		if c := strings.Compare(a.Machine, b.Machine); c != 0 {
			return c
		}
		return strings.Compare(a.Handle.Key, b.Handle.Key)
	})
	for _, a := range agents {
		if why, ok := out.Unread[a.Machine]; ok {
			out.Unknown[a.Agent] = "machine " + a.Machine + " was not read: " + why
		}
	}
	return out
}
