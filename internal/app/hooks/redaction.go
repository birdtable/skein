package hooks

// What clears a tool's output before the agent reads it (G-529): the tools
// [rules.redact] names and the Set its patterns make with skein's own.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// guardRedact is the name a clearing is recorded under.
const guardRedact = "redact"

// A Redaction is what a project clears: the tools whose output is read, and
// the Set that finds what to take out of it.
type Redaction struct {
	Tools []string
	Set   redact.Set
}

// RedactionOf is what f's roster clears: [rules.redact] as written, or
// roster.DefaultRedact's tools where it is not there, with the project's
// patterns beside skein's. A table that cannot be read whole, or a pattern
// that does not compile, is an error, so the output passes as it was given.
func RedactionOf(f *formation.Formation) (Redaction, error) {
	t, finds, err := read.Redact(read.Project, f.Path(), f.Source())
	if err != nil {
		return Redaction{}, err
	}
	if len(finds) > 0 {
		return Redaction{}, fmt.Errorf("%s", finds[0])
	}
	r := roster.DefaultRedact()
	if t.ToolsSet {
		r.Tools = t.Tools
	}
	var pats []redact.Pattern
	for _, p := range t.Patterns {
		r.Patterns = append(r.Patterns, roster.RedactPattern{Name: p.Name, Expr: p.Expr, File: p.At.File, Line: p.At.Line})
		pats = append(pats, redact.Pattern{ID: p.Name, Expr: p.Expr})
	}
	if _, bad := roster.CompileRedact(r, r.Tools); len(bad) > 0 {
		return Redaction{}, fmt.Errorf("%s", bad[0])
	}
	set, err := redact.NewSet(pats...)
	if err != nil {
		return Redaction{}, err
	}
	return Redaction{Tools: r.Tools, Set: set}, nil
}

// ClearOutput is the reply to a finished tool call in: the output with what
// a rule matched replaced, or the zero Reply. When the roster or the set
// cannot be read the output passes as the tool gave it and the failure is
// recorded as one the guard could not read (R9: this rewrite fails open); a
// clearing is recorded with the ids of the rules that fired, never the text.
func ClearOutput(in spec.Event, d Deps) spec.Reply {
	if in.Output == "" || d.Load == nil || d.Redaction == nil {
		return spec.Reply{}
	}
	unread := func(why error) spec.Reply {
		_ = RecordKind(d.Ctx, in, event.GuardUnread, map[string]any{keyReason: "the output was not cleared: " + why.Error(), keyTool: in.Tool}, d) //nolint:errcheck // fails open (R9)
		return spec.Reply{}
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return unread(err)
	}
	rd, err := d.Redaction(p.Tree.Formation)
	if err != nil {
		return unread(err)
	}
	r := ToolAfterRedact(rd.Set, rd.Tools, in.Tool, in.Output)
	if r.ToolOutput != nil {
		_ = RecordKind(d.Ctx, in, event.GuardDecision, map[string]any{keyGuard: guardRedact, keyDecision: "cleared", keyReason: "cleared " + strings.Join(r.ToolOutput.Rules, ", "), keyTool: in.Tool}, d) //nolint:errcheck // fails open (R9)
	}
	return r
}
