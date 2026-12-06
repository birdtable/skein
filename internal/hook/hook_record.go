package hook

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// record appends one line of the kind and data given, through app/hooks.
// A failed write is dropped: the hook fails open.
func (d Deps) record(in spec.Event, kind string, data map[string]any) {
	_ = hooks.RecordKind(d.ctx(), in, kind, data, d.Deps) //nolint:errcheck // fails open
}

func (d Deps) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

func (d Deps) ctx() context.Context {
	if d.Ctx == nil {
		return context.Background()
	}
	return d.Ctx
}

// From is the sender a prompt's wrapper names, "" for a prompt a person
// typed: app/hooks's, beside the record that uses it.
func From(prompt string) string { return hooks.From(prompt) }

// Why is the attention reason for a Notification's type.
func Why(t string) string { return hooks.Why(t) }

// HeadLen is how much of a prompt the spool keeps, redacted.
const HeadLen = hooks.HeadLen

func clip(s string, n int) string { return hooks.Clip(s, n) }
