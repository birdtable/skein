// Package levels is check's judgement of the roster's levels of autonomy:
// the level the autonomy key names must be one of the roster's
// [levels.<name>], a review budget a duration, earned_after a count of one
// or more, and each drop_on event one skein knows. Each finding names its
// line. It reads nothing: the values come in as the reader read them.
package levels

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// BaseLevel is the level of a roster whose autonomy names none: it asks for
// everything, and needs no table.
const BaseLevel = "base"

// The events a level may drop on.
const (
	EventModelChange = "model_change"
	EventRevert      = "revert"
	EventFailedAudit = "failed_audit"
)

// Events are the drop_on events skein knows, in the order the roster
// documents them.
func Events() []string { return []string{EventModelChange, EventRevert, EventFailedAudit} }

// unfed is whether ev is an event skein knows but has no source for: a
// level may name one, and it never fires.
func unfed(ev string) bool { return ev == EventFailedAudit }

// At is where a value was written: the file as the person knows it and its
// line, 0 when the file holds no line for it.
type At struct {
	File string
	Line int
}

// A Written is one key's value as written, and where; Set is false when
// the table leaves the key out.
type Written[T any] struct {
	V   T
	Set bool
	At  At
}

// A Level is one [levels.<name>] table's keys that check judges, each as
// written.
type Level struct {
	Name         string
	ReviewBudget Written[string]
	EarnedAfter  Written[int64]
	DropOn       Written[[]string]
}

// Autonomy is the level a file's autonomy key names, and where; an empty
// Name is a file that names none, which is the base level.
type Autonomy struct {
	Name string
	At   At
}

// A Finding is a value check refuses, or, with Note, one it takes but has
// something to say about.
type Finding struct {
	At   At
	Key  string
	Text string
	Note bool
}

func (f Finding) String() string { return fmt.Sprintf("%s:%d: %s", f.At.File, f.At.Line, f.Text) }

// Check judges the autonomy each file names against levels, then each
// level's keys, in the order given. A refusal is a finding without Note.
func Check(names []Autonomy, levels []Level) []Finding {
	var out []Finding
	known := make([]string, 0, len(levels))
	for _, l := range levels {
		known = append(known, l.Name)
	}
	for _, a := range names {
		out = append(out, autonomy(a, known)...)
	}
	for _, l := range levels {
		out = append(out, level(l)...)
	}
	return out
}

// autonomy refuses a name the roster's levels do not hold, with the
// nearest one when one is near.
func autonomy(a Autonomy, known []string) []Finding {
	if a.Name == "" || a.Name == BaseLevel {
		return nil
	}
	if slices.Contains(known, a.Name) {
		return nil
	}
	why := fmt.Sprintf("autonomy: %q is not one of the roster's levels", a.Name)
	switch near := nearest.Name(a.Name, known); {
	case len(known) == 0:
		why += ": skein.toml has no [levels.<name>]"
	case near != "":
		why += fmt.Sprintf(". Did you mean %s?", near)
	default:
		why += "; they are " + strings.Join(known, ", ")
	}
	return []Finding{{At: a.At, Key: "autonomy", Text: why}}
}

// level judges one level's review budget, earned_after and drop_on.
func level(l Level) []Finding {
	var out []Finding
	key := func(k string) string { return "levels." + l.Name + "." + k }
	if b := l.ReviewBudget; b.Set {
		if d, err := time.ParseDuration(b.V); err != nil || d <= 0 {
			out = append(out, Finding{At: b.At, Key: key("review_budget"),
				Text: fmt.Sprintf(`%s: %q is no duration: write one such as "30m" or "2h"`, key("review_budget"), b.V)})
		}
	}
	if e := l.EarnedAfter; e.Set && e.V < 1 {
		out = append(out, Finding{At: e.At, Key: key("earned_after"),
			Text: fmt.Sprintf("%s: %d clean outcomes earns nothing: write a count of 1 or more", key("earned_after"), e.V)})
	}
	if d := l.DropOn; d.Set {
		for _, ev := range d.V {
			out = append(out, dropOn(key("drop_on"), ev, d.At)...)
		}
	}
	return out
}

// dropOn refuses an event skein does not know and notes one it knows but
// cannot see happen.
func dropOn(key, ev string, at At) []Finding {
	if unfed(ev) {
		return []Finding{{At: at, Key: key, Note: true,
			Text: fmt.Sprintf("%s: %s is taken, but skein has no source for it, so it never drops the level", key, ev)}}
	}
	events := Events()
	if slices.Contains(events, ev) {
		return nil
	}
	why := fmt.Sprintf("%s: %q is not an event skein knows; they are %s", key, ev, strings.Join(events, ", "))
	if near := nearest.Name(ev, events); near != "" {
		why += fmt.Sprintf(". Did you mean %s?", near)
	}
	return []Finding{{At: at, Key: key, Text: why}}
}
