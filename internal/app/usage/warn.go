package usage

// What status and the morning report say of the budgets: a line for each
// agent whose day, or each open item, is at warn_at of its budget or past
// it. A warning stops nothing.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Of is Usage over the roster file under d, engine's reader (nil reads none) and the time
// now: an error where the roster's config could not be loaded. The budgets
// are skein.toml's and the kind files', so machine.toml is not read.
func Of(ctx context.Context, file string, d paths.Dirs, engine func(state string) spec.EngineUsage, now time.Time) (Report, error) {
	t, err := rostertree.Load(rostertree.Paths{Roster: file, Dirs: d})
	if err != nil {
		return Report{}, err
	}
	var e spec.EngineUsage
	if engine != nil {
		e = engine(d.State)
	}
	return Usage(ctx, Ask{Tree: t, Engine: e, Now: now}), nil
}

// WhereBudgeted is Of where the project sets a budget to be shown, and asked
// false, with a report of no rows and no engine asked, where it sets none: the
// warnings of a roster without a budget are none, and the engine's read of the
// month is not owed for them. A budget that could not be read is one set: it
// is asked, and says why it is unread (R5).
func WhereBudgeted(ctx context.Context, file string, d paths.Dirs, engine func(state string) spec.EngineUsage, now time.Time) (r Report, asked bool, err error) {
	t, err := rostertree.LoadJudged(rostertree.Paths{Roster: file, Dirs: d})
	if err != nil {
		return Report{}, false, err
	}
	if !Budgeted(t) {
		return Report{Project: t.Formation.Project}, false, nil
	}
	var e spec.EngineUsage
	if engine != nil {
		e = engine(d.State)
	}
	return Usage(ctx, Ask{Tree: t, Engine: e, Now: now}), true, nil
}

// Budgeted is whether the project or any kind sets a per_run or a per_item,
// or sets budgets that could not be read.
func Budgeted(t *domainroster.Tree) bool {
	for _, kind := range append([]string{""}, t.Kinds()...) {
		b, unread := Budgets(t, kind)
		if unread != "" {
			return true
		}
		for _, k := range []string{read.KeyPerRun, read.KeyPerItem} {
			if _, set := b.Limits[k]; set {
				return true
			}
		}
	}
	return false
}

// Warnings are r's lines for status and the morning report: each agent whose
// tokens over the day window are at warn_at of its ceiling or past it, then
// each open item at warn_at of its per_item or past it. An unread spend, no
// budget and an agent skein did not start say none.
func Warnings(r Report) []string {
	var out []string
	for _, row := range r.Rows {
		if row.Verdict == "warn" || row.Verdict == "past" {
			out = append(out, fmt.Sprintf("%s's tokens over the last %s are %s; nothing is stopped", row.Agent, r.Day, row.Reason))
		}
	}
	for _, it := range r.Items {
		if it.Verdict == "warn" || it.Verdict == "past" {
			out = append(out, fmt.Sprintf("%s on %s is %s of its item budget; nothing is stopped", it.Agent, it.Item, it.Reason))
		}
	}
	return out
}

// Unsaid is what a read of the budgets could not say, as the lines status
// prints under "not read": none where u read whole.
func Unsaid(u Report, err error) []string {
	switch {
	case err != nil:
		return []string{"budgets: the roster's config: " + err.Error()}
	case u.Unread != "":
		return []string{"budgets: " + u.Unread}
	}
	return nil
}

// Every is when something was last read, for a worker that reads it at most
// once in a while: the zero value is not read yet.
type Every struct {
	at    time.Time
	known bool
}

// Due is whether it is time to read again at now, every apart, and notes
// that it is read: a clock gone back is due too.
func (e *Every) Due(now time.Time, every time.Duration) bool {
	due := !e.known || now.Sub(e.at) >= every || now.Before(e.at)
	if due {
		e.at, e.known = now, true
	}
	return due
}
