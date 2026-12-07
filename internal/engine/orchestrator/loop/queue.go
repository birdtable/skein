package loop

import (
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// QueueOf is p, the plan a round applied, as the fleet's queue reads it:
// each agent p's actions name, once, in their order, held back where an
// action queues it or waits on it, started where one starts, resumes or
// restarts it, and unread where p refused it; and whole where p read
// the runtime's list and everything else it reads.
func QueueOf(p plan.Plan) spec.QueueRound {
	r := spec.QueueRound{Whole: p.Unread == "" && p.NoList == ""}
	at := map[string]int{}
	for _, a := range p.Actions {
		if a.Agent == "" {
			continue
		}
		i, ok := at[a.Agent]
		if !ok {
			i = len(r.Sights)
			at[a.Agent] = i
			r.Sights = append(r.Sights, spec.QueueSight{Agent: a.Agent})
		}
		s := &r.Sights[i]
		switch a.Do {
		case plan.Queued, plan.Wait:
			s.Held = true
			if a.Until != nil {
				s.Until = a.Until.UTC()
			}
		case plan.Start, plan.Resume, plan.Restart:
			s.Started = true
		case plan.Refused:
			s.Unread = true
		}
	}
	return r
}
