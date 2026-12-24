package ledgercheck

import (
	"fmt"

	"github.com/dustin/go-humanize/english"
)

// A Mark is how a said line stands, which the surface colours it by.
type Mark int

// The marks.
const (
	Plain Mark = iota
	Whole
	Broke
	Attention
)

// A Line is one line of what skein verify says.
type Line struct {
	Mark Mark
	Text string
}

// Said is r in words: each chain whole with its lines and head, or the line
// that breaks it, and under it each of its anchors, and each gap with its
// reason.
func (r Report) Said() []Line {
	var out []Line
	say := func(m Mark, format string, args ...any) { out = append(out, Line{m, fmt.Sprintf(format, args...)}) }
	if len(r.Chains) == 0 {
		say(Plain, "%s's history in skein-engine holds no line", r.Project)
	}
	for _, c := range r.Chains {
		if b := c.Breaks; b != nil {
			say(Broke, "%s on %s: the chain breaks at line %d, seq %d: its %s does not hold", r.Project, c.Machine, b.Line, b.Seq, b.Kind)
		} else {
			say(Whole, "%s on %s: %s, the chain whole, head %s", r.Project, c.Machine, english.Plural(c.Lines, "line", "lines"), short(c.Head))
		}
		for _, a := range c.Anchors {
			at := a.At.UTC().Format("2006-01-02 15:04 UTC")
			switch {
			case !a.Holds:
				say(Broke, "  %s anchored line %d at %s, and the chain no longer holds it", at, a.Seq, short(a.Hash))
			case a.Reason != "":
				say(Attention, "  %s gap at line %d (%s): %s", at, a.Seq, a.Kind, a.Reason)
			default:
				say(Plain, "  %s anchored line %d (%s), receipt %s", at, a.Seq, a.Kind, a.Receipt)
			}
		}
	}
	return out
}

// short is a hash's first seven characters.
func short(h string) string { return h[:min(len(h), 7)] }

// Say says each of Said's lines through say, painted by its mark. A plain
// line is as it is.
func (r Report) Say(say func(format string, a ...any), whole, broke, attention func(string) string) {
	paint := []func(string) string{Plain: func(s string) string { return s }, Whole: whole, Broke: broke, Attention: attention}
	for _, l := range r.Said() {
		say("%s", paint[l.Mark](l.Text))
	}
}
