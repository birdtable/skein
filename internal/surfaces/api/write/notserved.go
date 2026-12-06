package write

import (
	"context"
	"fmt"
)

// NotServed is a call of the Write API this build does not serve. It is an error,
// never a silent success, so a form that calls early says what it lacks.
type NotServed struct {
	Call string
}

func (e *NotServed) Error() string {
	return fmt.Sprintf("write: %s is not served", e.Call)
}

// NotYet is the Write API in this build: every call is NotServed.
type NotYet struct{}

var _ API = NotYet{}

// Record is NotServed.
func (NotYet) Record(context.Context, Kind, Fields, Keys) (Position, error) {
	return Position{}, &NotServed{Call: "Record"}
}

// Facts is NotServed.
func (NotYet) Facts(context.Context, string, Cursor, []Fact) (Position, error) {
	return Position{}, &NotServed{Call: "Facts"}
}

// Command is NotServed.
func (NotYet) Command(context.Context, Command) (Outcome, error) {
	return Outcome{}, &NotServed{Call: "Command"}
}
