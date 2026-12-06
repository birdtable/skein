// Package usage is the application's questions about tokens: each agent's
// and each role's tokens against its budget, read from each session's own
// transcript, and, with resources, memory and CPU over the samples the
// resource sampler keeps. Neither is built, so each says so as a typed
// value.
package usage

import (
	"context"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A NotBuiltError is a question this version cannot answer: the
// command as a person types it.
type NotBuiltError struct {
	Command string
}

func (e *NotBuiltError) Error() string {
	return e.Command + " is not built"
}

// A Budget is a budget as it was read. One that could not be read says
// why in Unread, and its Tokens mean nothing: unread, never 0.
type Budget struct {
	Tokens int64
	Unread string
}

// String is the budget as a person reads it.
func (b Budget) String() string {
	if b.Unread != "" {
		return "unread (" + b.Unread + ")"
	}
	return strconv.FormatInt(b.Tokens, 10)
}

// A Row is one agent's tokens against its budget, by its role.
type Row struct {
	Agent  string
	Role   string
	Tokens int64
	Budget Budget
}

// A Report is usage's answer, a row an agent.
type Report struct {
	Rows []Row
}

// Usage is each agent's and each role's tokens against budget. Not built:
// it answers with a NotBuiltError and no report.
func Usage(context.Context) (Report, error) {
	return Report{}, &NotBuiltError{Command: names.Usage}
}

// Resources is each agent's, role's and project's memory and CPU over the
// sampler's history. Not built: it answers with a NotBuiltError.
func Resources(context.Context) (Report, error) {
	return Report{}, &NotBuiltError{Command: names.Usage + " --resources"}
}
