package report

// The notices sent over the span, by recipient: how many went and how many
// failed, and the notices to the operator not getting through, which only a
// person can fix, under Needs you.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NoticesNeed is the kind of the Needs-you item while the notices to the
// operator fail, and the minutes its review takes.
const NoticesNeed = "notices not delivered"

// Told is one recipient's notices over the span: how many were delivered
// and how many failed, by their last try.
type Told struct {
	To        string `json:"to"`
	Delivered int    `json:"delivered"`
	Failed    int    `json:"failed"`
}

// told counts in.Questions.Notices by recipient, each row by its last send
// or try in the span, and puts the notices to the operator that fail under
// Needs you.
func (r *Report) told(in Inputs) {
	by := map[string]*Told{}
	for _, n := range in.Questions.Notices {
		at := n.Sent
		if n.State == spec.NoticeFailed {
			at = n.Tried
		}
		if (n.State != spec.NoticeSent && n.State != spec.NoticeFailed) || at.Before(in.Since) || at.After(in.Now) {
			continue
		}
		t := by[n.To]
		if t == nil {
			t = &Told{To: n.To}
			by[n.To] = t
		}
		if n.State == spec.NoticeSent {
			t.Delivered++
		} else {
			t.Failed++
		}
	}
	for _, t := range by {
		r.Told = append(r.Told, *t)
	}
	slices.SortFunc(r.Told, func(a, b Told) int { return cmp.Compare(a.To, b.To) })
	if f, fails := spec.FailingOf(in.Questions.Notices); fails {
		r.NeedsYou = append(r.NeedsYou, Need{Kind: NoticesNeed, What: spec.NoticesHeadline + ": " + f.What(in.Now.Location()), Minutes: Minutes[NoticesNeed]})
	}
}

// toldSection is each recipient's line: delivered and failed.
func toldSection(b *strings.Builder, l []Told) {
	if len(l) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Notices sent\n\n")
	for _, t := range l {
		fmt.Fprintf(b, "- %s: %d delivered, %d failed\n", t.To, t.Delivered, t.Failed)
	}
}
