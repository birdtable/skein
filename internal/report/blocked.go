package report

// Minutes a session sat blocked on a person: a question the ask
// guard let through to wait, from its guard.decision line to the end of
// the same tool call, summed per phase and per config version, so a change
// to the phase or the roster shows in the minutes. A question whose call
// has not ended in the span is unread, never 0 minutes.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Blocked is the questions that waited for a person under one phase and
// one config version: how many, the minutes they waited, and how many have
// no end in the span, whose minutes are unread.
type Blocked struct {
	Phase     string  `json:"phase"`
	Config    string  `json:"config"`
	Questions int     `json:"questions"`
	Minutes   float64 `json:"minutes"`
	Unread    int     `json:"unread"`
}

// blocked fills r.Blocked from in's events: each ask guard's allow that
// held a question, ended by the tool call's tool.after or tool.failed.
func (r *Report) blocked(in Inputs) {
	type wait struct {
		at          time.Time
		phase, conf string
	}
	starts := map[string]wait{}
	var order []string
	ends := map[string]time.Time{}
	for _, e := range in.Events.Events {
		use := e.Str(spec.KeyUseID)
		switch {
		case use == "":
		case e.Kind == spec.SpoolGuardDecision && e.Str("guard") == spec.GuardAskName && e.Str("decision") == spec.GuardAllow:
			if _, ok := starts[use]; !ok {
				starts[use] = wait{at: e.TS, phase: e.Str("phase"), conf: e.ConfigVer}
				order = append(order, use)
			}
		case e.Kind == spec.SpoolToolAfter || e.Kind == spec.SpoolToolFailed:
			if _, ok := ends[use]; !ok {
				ends[use] = e.TS
			}
		}
	}
	by := map[[2]string]*Blocked{}
	for _, use := range order {
		w := starts[use]
		k := [2]string{w.phase, w.conf}
		if by[k] == nil {
			by[k] = &Blocked{Phase: w.phase, Config: w.conf}
		}
		b := by[k]
		b.Questions++
		if end, ok := ends[use]; ok && !end.Before(w.at) {
			b.Minutes += end.Sub(w.at).Minutes()
		} else {
			b.Unread++
		}
	}
	for _, b := range by {
		r.Blocked = append(r.Blocked, *b)
	}
	slices.SortFunc(r.Blocked, func(a, b Blocked) int {
		return cmp.Or(strings.Compare(a.Phase, b.Phase), strings.Compare(a.Config, b.Config))
	})
}

// blockedSection is the minutes sessions sat blocked on a person.
func blockedSection(b *strings.Builder, l []Blocked) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Blocked on a person\n\n")
	if len(l) == 0 {
		p("None.\n")
	}
	for _, x := range l {
		line := fmt.Sprintf("- phase %s, config %s: %s, %.0f min", orUnread(x.Phase), orUnread(x.Config), english.Plural(x.Questions, "question", ""), x.Minutes)
		if x.Unread > 0 {
			line += fmt.Sprintf(", %d with no end yet, unread", x.Unread)
		}
		p("%s\n", line)
	}
}

// orUnread is s, or "unread" for none.
func orUnread(s string) string { return cmp.Or(s, "unread") }
