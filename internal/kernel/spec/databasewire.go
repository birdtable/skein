package spec

import (
	"context"
	"encoding/json"
	"errors"
)

// A DatabaseMessage is one ask of skein-database. Args are the method's
// parameters in their order, the context and an output stream left out. Run
// and Number name the asker's run and count its messages, from 1. Copy names
// the copy of the database a write is meant for, as an answer named it: a
// restore makes another, which refuses the write (ErrDatabaseReplaced).
type DatabaseMessage struct {
	Version int
	Name    string
	Run     string
	Number  uint64
	Copy    string `json:",omitempty"`
	Args    []json.RawMessage
}

// A DatabaseAnswer is what a message came to: the method's results in their
// order, the error left out, and the error apart. A method that writes to a
// stream answers with what it wrote, as the first result. Copy names the copy
// of the database that answered.
type DatabaseAnswer struct {
	Results []json.RawMessage
	Refused *DatabaseRefusal
	Copy    string `json:",omitempty"`
	// Standing is filled by the client, from the answer's headers.
	Standing DatabaseStanding `json:"-"`
}

// A DatabaseRefusal is an error the database answered with. Kind names the
// error of this package it is, so errors.Is holds on the asker's side too,
// and is "" for any other.
type DatabaseRefusal struct {
	Kind string
	Text string
	// What stood in the write's way, for a refusal that holds it.
	Notice  *Notice    `json:",omitempty"`
	Binding *Binding   `json:",omitempty"`
	Configs *ConfigRow `json:",omitempty"`
	// Bound is a start's, which is decided again over it.
	Bound *BindingInTheWay `json:",omitempty"`
}

// databaseErrorKinds are the errors an asker tells apart.
func databaseErrorKinds() map[string]error {
	return map[string]error{
		"at_bound": ErrDatabaseAtBound, "no_agent_state": ErrNoAgentState, "no_binding": ErrNoBinding,
		"no_config": ErrNoConfig, "not_closed": ErrNotClosed, "not_reopened": ErrNotReopened, "not_stepped": ErrNotStepped, "not_yet": ErrNotYet,
		"notice_exists": ErrNoticeExists, "not_writer": ErrNotWriter, "refused_row": ErrRefusedRow, "replaced": ErrDatabaseReplaced,
	}
}

// RefusalOf is err as an answer carries it. A failed step whose database
// did not close either is ErrNotStepped: that one holds the Engine's start.
func RefusalOf(err error) *DatabaseRefusal {
	r := &DatabaseRefusal{Text: err.Error()}
	for kind, is := range databaseErrorKinds() {
		if errors.Is(err, is) {
			r.Kind = kind
			if is == ErrNotStepped { //nolint:errorlint // the table's own value, not a chain
				break
			}
		}
	}
	if e, ok := errors.AsType[*NoticeTaken](err); ok {
		r.Notice = &e.Held
	}
	if e, ok := errors.AsType[*BindingTaken](err); ok {
		r.Binding = &e.Held
	}
	if e, ok := errors.AsType[*ConfigsTaken](err); ok {
		r.Configs = &e.Held
	}
	if e, ok := errors.AsType[*BindingInTheWay](err); ok {
		r.Bound = e
	}
	return r
}

func (r *DatabaseRefusal) Error() string { return r.Text }

// Unwrap is the refusal that holds what stood in the way, else the error
// Kind names, nil where it names none.
func (r *DatabaseRefusal) Unwrap() error {
	switch {
	case r.Notice != nil:
		return &NoticeTaken{Held: *r.Notice}
	case r.Binding != nil:
		return &BindingTaken{Held: *r.Binding}
	case r.Configs != nil:
		return &ConfigsTaken{Held: *r.Configs}
	case r.Bound != nil:
		return r.Bound
	}
	return databaseErrorKinds()[r.Kind]
}

// A SentWrite names one message that writes: the asker's run and the
// message's number in it. A database stores the same one once, however
// often it is sent.
type SentWrite struct {
	Run    string `json:"run,omitempty"`
	Number uint64 `json:"number,omitempty"`
}

type keptElsewhereKey struct{}

// WithKeptElsewhere is ctx for a write that something else keeps until it is
// answered, as an unsent event's file does, and that is asked for again: once
// its caller leaves, no queue holds it.
func WithKeptElsewhere(ctx context.Context) context.Context {
	return context.WithValue(ctx, keptElsewhereKey{}, true)
}

// KeptElsewhere is whether ctx's write is kept so.
func KeptElsewhere(ctx context.Context) bool { return ctx.Value(keptElsewhereKey{}) != nil }

type sentWriteKey struct{}

// WithSentWrite is ctx for the write w's message asks for.
func WithSentWrite(ctx context.Context, w SentWrite) context.Context {
	return context.WithValue(ctx, sentWriteKey{}, w)
}

// SentWriteOf is the message ctx's write was asked by, and whether it was
// asked by one.
func SentWriteOf(ctx context.Context) (SentWrite, bool) {
	w, ok := ctx.Value(sentWriteKey{}).(SentWrite)
	return w, ok
}
