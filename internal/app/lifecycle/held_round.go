package lifecycle

import "fmt"

// QueuedUnderRound is how send and release end when another command holds
// the project's round lock: what is held for agent is queued, not
// delivered, never said as done. holder is who holds the lock, as
// its note says, sendCmd the command that does not wait, and
// watching whether the Engine's worker runs the project's rounds: its next
// round delivers the notes, and with none only the agent's hook or the
// line to run does.
func QueuedUnderRound(project, agent, holder, sendCmd string, watching bool) string {
	what := fmt.Sprintf("queued, not delivered: what is held for %s waits in its inbox, as %s's round lock is held (by %s) and %s does not wait it out. ",
		agent, project, holder, sendCmd)
	if watching {
		return what + "The watch delivers it in its next round"
	}
	return what + "No watch runs, so it waits until " + agent + "'s hook takes it or the line below is run once that round is over"
}
