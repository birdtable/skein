package guard

// The held-message guard's decision (#938, B-492): a SendMessage to a
// roster agent whose session does not run is denied and held for skein to
// wake it, and one to an agent the operator is focused on waits for the
// focus to end. It reads nothing: the hook reads the roster, the process
// table and the talk window and hands the answers in. It fails open (R9,
// R5): a state that could not be read lets the message go through, and
// the decision says what was unread, never that the receiver was down.

// HeldTool is the runtime tool the held-message guard holds.
const HeldTool = "SendMessage"

// A HeldInput is what the held-message guard decides on.
type HeldInput struct {
	// Sender is the agent sending, and Receiver the roster agent the message
	// goes to, "" when it names none of this roster.
	Sender, Receiver string
	// Runs is whether the receiver's session runs, and RunsErr why that
	// could not be read.
	Runs    bool
	RunsErr error
	// Focused is whether the operator has focused on the receiver, read
	// only for a session that runs.
	Focused bool
	// ReadErr is any other read that failed: the roster, a stop's record.
	ReadErr error
}

// Why a message is held, the Reason of a Deny from Held.
const (
	HeldDown    = "the receiver's session does not run"
	HeldFocused = "the operator is focused on the receiver"
)

// Held is the held-message guard's decision on in: a message to a receiver
// that is down, or focused on by the operator, is denied with why; an unread
// state is let through with the reason; anything else is the zero Decision.
func Held(in HeldInput) Decision {
	switch {
	case in.Receiver == "" || in.Receiver == in.Sender:
		return Decision{}
	case in.ReadErr != nil:
		return Decision{Held: true, Reason: "the receiver's state could not be read, so the message passed: " + in.ReadErr.Error()}
	case in.RunsErr != nil:
		return Decision{Held: true, Reason: "whether the receiver runs could not be read, so the message passed: " + in.RunsErr.Error()}
	case !in.Runs:
		return Decision{Deny: true, Reason: HeldDown}
	case in.Focused:
		return Decision{Deny: true, Reason: HeldFocused}
	}
	return Decision{}
}
