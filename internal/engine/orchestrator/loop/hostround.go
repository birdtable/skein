package loop

import (
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// HostRoundOf is the starts of p, the plan a round applied, as the Host's
// queue reads them, whole where QueueOf's is. A start the machine cap, the
// memory or the account guard queued waits for a place, memory or a login,
// and so does each queued behind it. The fleet's own limits, its phase and
// its parents hold a start without the Host waiting on anything.
func HostRoundOf(p plan.Plan) spec.HostRound {
	r := spec.HostRound{Project: p.Project, Whole: QueueOf(p).Whole}
	// what the head of the queue waits for, which those behind it do too
	head := ""
	for _, a := range p.Actions {
		if a.Agent == "" {
			continue
		}
		s := spec.HostWaiting{Agent: a.Agent, Reason: a.Reason}
		switch a.Do {
		case plan.Start, plan.Resume, plan.Restart:
			s.Started = true
		case plan.Queued:
			if a.Guard == behind {
				s.WaitsFor = head
				break
			}
			s.WaitsFor = waitsFor(a.Guard)
			if guard.Room(a.Guard) {
				head = s.WaitsFor
			}
		case plan.Wait, plan.Refused, plan.Blocked:
		default:
			continue
		}
		r.Starts = append(r.Starts, s)
	}
	return r
}

// behind is the guard of a start queued behind one that does not fit.
const behind = "queue"

// waitsFor is what a start the guard called name queued waits for on the
// machine, empty where it is none of the machine's.
func waitsFor(name string) string {
	switch name {
	case guard.NameMachine:
		return spec.WaitsForPlace
	case guard.NameMemory:
		return spec.WaitsForMemory
	case guard.NameAccount:
		return spec.WaitsForLogin
	}
	return ""
}
