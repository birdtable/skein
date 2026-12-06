package approvals

import (
	"context"
	"fmt"
)

// NotServed is a call of the Approvals API this build does not serve. It is an
// error, never a silent success: an empty Pending would read as nothing
// waiting on a person.
type NotServed struct {
	Call string
}

func (e *NotServed) Error() string {
	return fmt.Sprintf("approvals: %s is not served", e.Call)
}

// NotYet is the Approvals API in this build: every call is NotServed.
type NotYet struct{}

var _ API = NotYet{}

// Pending is NotServed.
func (NotYet) Pending(context.Context, Filter) ([]Decision, error) {
	return nil, &NotServed{Call: "Pending"}
}

// Decide is NotServed.
func (NotYet) Decide(context.Context, ID, Outcome, Digest, Reason) (Decision, error) {
	return Decision{}, &NotServed{Call: "Decide"}
}

// Answer is NotServed.
func (NotYet) Answer(context.Context, ID, string) (Decision, error) {
	return Decision{}, &NotServed{Call: "Answer"}
}
