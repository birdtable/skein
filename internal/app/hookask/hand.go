package hookask

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EnvAsked is the variable the small hook program hands skein's own hook an
// ask in: the program asked the Engine and got no answer, or could not read
// the payload, so skein's hook decides what that means without asking again
// (internal/hook's askEngine). Only the hook reads it.
const EnvAsked = "SKEIN_HOOK_ASKED"

// EnvLook is the variable the small hook program sets for the skein it has
// look: it waits at a stop itself, and skein asks the watchers once and
// waits for nothing. It is a name of its own, and no cause in EnvAsked, for
// a skein of before it put back beside a newer session's hooks: that one
// does not know it, and waits itself as it always did.
const EnvLook = "SKEIN_HOOK_LOOK"

// The causes an ask that got no answer is handed on with, each the sentinel
// Err rebuilds.
const (
	CauseRestarting = "restarting"
	CauseDown       = "down"
	CauseNotSetUp   = "not-set-up"
	CauseSlow       = "slow"
	CauseDeadline   = "deadline"
	CauseDoor       = "door"
	CauseNotAsked   = "not-asked"
	CauseUnread     = "unread"
	CauseFailed     = "failed"
)

// ErrPayloadUnread is the ask that was never put: the runtime's payload
// could not be read.
var ErrPayloadUnread = errors.New("the event on the hook's stdin did not read")

// Handed is an ask the small hook program hands on: its question's id, how
// long the Engine was waited for, why it gave no answer and that error's
// text, and the entry's deadline, by which skein's hook answers too.
type Handed struct {
	ID     string        `json:"id,omitempty"`
	Waited time.Duration `json:"waited_ns"`
	Cause  string        `json:"cause"`
	Text   string        `json:"text,omitempty"`
	By     time.Time     `json:"by"`
}

// Hand is the Handed of the ask a came back as, for question id, with the
// entry's deadline by: nil where the Engine answered.
func Hand(id string, a Asked, by time.Time) *Handed {
	if a.Err == nil {
		return nil
	}
	return &Handed{ID: id, Waited: time.Since(a.Began), Cause: CauseOf(a.Err), Text: a.Err.Error(), By: by}
}

// Encode is h as EnvAsked carries it.
func (h Handed) Encode() string {
	b, err := json.Marshal(h)
	if err != nil {
		return "" // a struct of strings, a duration and a time always marshals
	}
	return string(b)
}

// HandedFrom is the Handed s carries, and false where s is empty or no
// Handed: skein's hook then asks the Engine itself.
func HandedFrom(s string) (Handed, bool) {
	if s == "" {
		return Handed{}, false
	}
	var h Handed
	if err := json.Unmarshal([]byte(s), &h); err != nil || h.Cause == "" {
		return Handed{}, false
	}
	return h, true
}

// CauseOf is the cause err is handed on with: the most particular sentinel
// it is, restarting before down, CauseFailed for none of them.
func CauseOf(err error) string {
	switch {
	case errors.Is(err, ErrPayloadUnread):
		return CauseUnread
	case errors.Is(err, spec.ErrEngineRestarting):
		return CauseRestarting
	case errors.Is(err, spec.ErrEngineDown):
		return CauseDown
	case errors.Is(err, spec.ErrFleetNotSetUp):
		return CauseNotSetUp
	case errors.Is(err, spec.ErrEngineSlow):
		return CauseSlow
	case errors.Is(err, context.DeadlineExceeded):
		return CauseDeadline
	case errors.Is(err, spec.ErrDoorMismatch):
		return CauseDoor
	case errors.Is(err, spec.ErrEngineNotAsked):
		return CauseNotAsked
	}
	return CauseFailed
}

// Err is the error the handed ask ended on, rebuilt: its text as it was,
// and errors.Is true of the sentinel its cause names.
func (h Handed) Err() error {
	var of error
	switch h.Cause {
	case CauseUnread:
		of = ErrPayloadUnread
	case CauseRestarting:
		of = spec.ErrEngineRestarting
	case CauseDown:
		of = spec.ErrEngineDown
	case CauseNotSetUp:
		of = spec.ErrFleetNotSetUp
	case CauseSlow:
		of = spec.ErrEngineSlow
	case CauseDeadline:
		of = context.DeadlineExceeded
	case CauseDoor:
		of = spec.ErrDoorMismatch
	case CauseNotAsked:
		of = spec.ErrEngineNotAsked
	}
	text := h.Text
	if text == "" {
		text = "the Engine gave no answer"
	}
	return handedErr{text: text, of: of}
}

// handedErr is a handed ask's error: the text it had, and the sentinel it
// was, nil for CauseFailed.
type handedErr struct {
	text string
	of   error
}

func (e handedErr) Error() string { return e.text }
func (e handedErr) Unwrap() error { return e.of }
