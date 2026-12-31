package spec

import (
	"context"
	"encoding/json"
	"errors"
)

// A DatabaseMessage is one ask of skein-database. Args are the method's
// parameters in their order, the context and an output stream left out. Run
// and Number name the asker's run and count its messages, from 1.
type DatabaseMessage struct {
	Version int
	Name    string
	Run     string
	Number  uint64
	Args    []json.RawMessage
}

// A DatabaseAnswer is what a message came to: the method's results in their
// order, the error left out, and the error apart. A method that writes to a
// stream answers with what it wrote, as the first result.
type DatabaseAnswer struct {
	Results []json.RawMessage
	Refused *DatabaseRefusal
	// Standing is filled by the client, from the answer's headers.
	Standing DatabaseStanding `json:"-"`
}

// A DatabaseRefusal is an error the database answered with. Kind names the
// error of this package it is, so errors.Is holds on the asker's side too,
// and is "" for any other.
type DatabaseRefusal struct {
	Kind string
	Text string
}

// databaseErrorKinds are the errors an asker tells apart.
func databaseErrorKinds() map[string]error {
	return map[string]error{
		"at_bound": ErrDatabaseAtBound, "no_agent_state": ErrNoAgentState, "no_binding": ErrNoBinding,
		"no_config": ErrNoConfig, "not_closed": ErrNotClosed, "not_stepped": ErrNotStepped, "not_yet": ErrNotYet,
		"notice_exists": ErrNoticeExists, "refused_row": ErrRefusedRow,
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
	return r
}

func (r *DatabaseRefusal) Error() string { return r.Text }

// Unwrap is the error Kind names, nil where it names none.
func (r *DatabaseRefusal) Unwrap() error { return databaseErrorKinds()[r.Kind] }

// A SentWrite names one message that writes: the asker's run and the
// message's number in it. A database stores the same one once, however
// often it is sent.
type SentWrite struct {
	Run    string
	Number uint64
}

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
