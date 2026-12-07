package spec

import "time"

// A QueueSight is what one round's plan said of one agent's start: held
// back (queued, or waiting) until Until, if set; Started, the round started,
// resumed or restarted it; Unread, the plan refused it for what it could
// not read, so it was not judged. The Orchestrator's round makes it and
// the Host's rows sender turns it into the fleet's queue rows.
type QueueSight struct {
	Agent                 string
	Held, Started, Unread bool
	Until                 time.Time
}

// A QueueRound is a round's plan as the fleet's queue reads it: a sight
// of each agent the plan named, in its order, and Whole, that the plan read
// everything it reads; a round not whole withdraws no start (R5).
type QueueRound struct {
	Sights []QueueSight
	Whole  bool
}
