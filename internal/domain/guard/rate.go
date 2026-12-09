package guard

// The message rate guard's decision (#937): per sender and receiver, at most
// Limit messages in Window, and the next is denied with "batch it". It reads
// nothing: the hook counts the sends in the sentlog and hands the count in.
// It fails open (R9): a count that could not be read lets the message go,
// and the decision says what was unread, never that the count was low.

import (
	"fmt"
	"time"
)

// RateTool is the runtime tool the rate guard holds.
const RateTool = "SendMessage"

// A RateInput is what the rate guard decides on.
type RateInput struct {
	// To is the receiver; a message with none is not counted.
	To string
	// Count is the messages already sent to To inside Window, and CountErr
	// why it could not be read.
	Count    int
	CountErr error
	// Limit is message_max, and Window what it counts over.
	Limit  int
	Window time.Duration
}

// Rate is the rate guard's decision on in: a count at the limit is denied
// with "batch it", an unread count is let through with the reason, and
// anything else is the zero Decision.
func Rate(in RateInput) Decision {
	switch {
	case in.To == "":
		return Decision{}
	case in.CountErr != nil:
		return Decision{Held: true, Reason: "the message count could not be read, so the message passed: " + in.CountErr.Error()}
	case in.Count < in.Limit:
		return Decision{}
	}
	return Decision{Deny: true, Reason: fmt.Sprintf("batch it: one message per checkpoint. You sent %s %d messages in the last %s, and the limit is %d. Put what you have into one message at your next checkpoint.",
		in.To, in.Count, in.Window, in.Limit)}
}
