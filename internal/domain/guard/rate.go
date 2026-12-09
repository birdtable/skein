package guard

// The message rate guard's decision (#937): per sender and receiver, Limit
// messages in Window go as sent; past it, up to Ceiling, a message is turned
// into a note in the receiver's inbox, which skein delivers with the others
// held there, so nothing a lead sends its report is lost to the limit; past
// the ceiling a message is refused, so a sender in a loop still stops. It
// reads nothing: the hook counts the sends and hands the count in.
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
	// Limit is message_max, Ceiling message_ceiling, and Window what both
	// count over.
	Limit   int
	Ceiling int
	Window  time.Duration
}

// Rate is the rate guard's decision on in: a count under the limit is the
// zero Decision; from the limit to the ceiling the message is denied as sent
// and Digest, for the caller to hold in the inbox, with the reason it gives
// when it cannot; at the ceiling it is denied. An unread count is let
// through with the reason.
func Rate(in RateInput) Decision {
	switch {
	case in.To == "":
		return Decision{}
	case in.CountErr != nil:
		return Decision{Held: true, Reason: "the message count could not be read, so the message passed: " + in.CountErr.Error()}
	case in.Count < in.Limit:
		return Decision{}
	case in.Count < in.Ceiling:
		return Decision{Deny: true, Digest: true, Reason: fmt.Sprintf("batch it: one message per checkpoint. You sent %s %d messages in the last %s, and the limit is %d. Put what you have into one message at your next checkpoint.",
			in.To, in.Count, in.Window, in.Limit)}
	}
	return Decision{Deny: true, Reason: fmt.Sprintf("stopped: you sent %s %d messages in the last %s, and %d is the ceiling, past which a sender is taken to be in a loop. Nothing more to %s goes until the window clears.",
		in.To, in.Count, in.Window, in.Ceiling, in.To)}
}
