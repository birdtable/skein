package perf

// The silent budget's figure for the rows a screen shows of each agent
// (agent_shown). Such a row is written over in place, so its table gains none
// and a count of rows never sees a write (RowFigures). Each of its values
// says when it was last written, and that is counted here.

import (
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ShownTable is the table the figure is of.
const ShownTable = spec.MovedAgentShown

// ShownFigure is the values of agents' rows last written at since or after
// it, scaled from took to an hour. It is the least that was written, as a
// value written twice says its last time alone, and 0 is none at all. An
// agent with no row, or whose state no round has told, leaves it unread: the
// loop did not keep its rows, so none written says nothing.
func ShownFigure(shown []spec.AgentShown, agents []string, since time.Time, took time.Duration) Figure {
	f := Figure{Name: SilentRows, Of: ShownTable}
	if took <= 0 {
		f.Unread = noTime
		return f
	}
	for _, a := range agents {
		if !slices.ContainsFunc(shown, func(s spec.AgentShown) bool { return s.Agent == a && s.State != nil }) {
			f.Unread = fmt.Sprintf("no row says what %s does", a)
			return f
		}
	}
	written := 0
	for _, s := range shown {
		for _, at := range writtenAt(s) {
			if !at.Before(since) {
				written++
			}
		}
	}
	f.Value, f.Read = float64(written)*float64(time.Hour)/float64(took), true
	return f
}

// writtenAt is when each value s holds was last written.
func writtenAt(s spec.AgentShown) []time.Time {
	var at []time.Time
	if s.State != nil {
		at = append(at, s.State.At)
	}
	if s.Context != nil {
		at = append(at, s.Context.At)
	}
	if s.Work != nil {
		at = append(at, s.Work.At)
	}
	if s.Need != nil {
		at = append(at, s.Need.At)
	}
	if s.Pane != nil {
		at = append(at, s.Pane.At)
	}
	return at
}

// WithShown is figs with shown in the place of its table's count of rows, or
// after them where no figure is that table's.
func WithShown(figs []Figure, shown Figure) []Figure {
	out := slices.DeleteFunc(slices.Clone(figs), func(f Figure) bool { return f.Name == shown.Name && f.Of == shown.Of })
	return append(out, shown)
}
