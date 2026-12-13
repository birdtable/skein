package plan

// Within is whether every action of p but a leave is one of shown's, each
// once and the same in all that changes what it does: what a round of the
// fleet's own left of the plan a person was shown, and nothing it did not
// show (R1).
func (p Plan) Within(shown Plan) bool {
	left := map[same]int{}
	for _, a := range shown.Actions {
		left[sameness(a)]++
	}
	for _, a := range p.Actions {
		if a.Do == Leave {
			continue
		}
		if left[sameness(a)] == 0 {
			return false
		}
		left[sameness(a)]--
	}
	return true
}

// same is an action's fields that change what it does, its words left out.
type same struct {
	do, agent, kind, then, pin string
	fresh, pastLimit           bool
}

func sameness(a Action) same {
	return same{a.Do, a.Agent, a.Kind, a.Then, a.AccountPin, a.Fresh, a.PastLimit}
}
