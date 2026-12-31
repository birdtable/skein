package perf

// The silent budget's figure for the rows a screen shows of each agent
// (agent_shown). Such a row is written over in place, so its table gains none
// and a count of rows never sees a write (RowFigures). Each of its values
// says when it was last written, and that is counted here.

import (
	"encoding/json"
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

// ShownWrites names each value ShownFigure counts: its agent, when past since
// it was written and what it says, a line each, the earliest first.
func ShownWrites(shown []spec.AgentShown, since time.Time) []string {
	type write struct {
		at   time.Time
		line string
	}
	var writes []write
	for _, s := range shown {
		for _, v := range valuesOf(s) {
			if v.at.Before(since) {
				continue
			}
			said, err := json.Marshal(v.value)
			if err != nil {
				said = []byte(err.Error())
			}
			writes = append(writes, write{v.at, fmt.Sprintf("%s's %s at +%s: %s", s.Agent, v.name, v.at.Sub(since).Round(time.Millisecond), said)})
		}
	}
	slices.SortFunc(writes, func(a, b write) int { return a.at.Compare(b.at) })
	out := make([]string, 0, len(writes))
	for _, w := range writes {
		out = append(out, w.line)
	}
	return out
}

// writtenAt is when each value s holds was last written.
func writtenAt(s spec.AgentShown) []time.Time {
	var at []time.Time
	for _, v := range valuesOf(s) {
		at = append(at, v.at)
	}
	return at
}

// shownValue is one value of a row, by the name it is told by.
type shownValue struct {
	name  string
	at    time.Time
	value any
}

// valuesOf is each value s holds.
func valuesOf(s spec.AgentShown) []shownValue {
	var out []shownValue
	if s.State != nil {
		out = append(out, shownValue{"state", s.State.At, s.State})
	}
	if s.Context != nil {
		out = append(out, shownValue{"context", s.Context.At, s.Context})
	}
	if s.Work != nil {
		out = append(out, shownValue{"work", s.Work.At, s.Work})
	}
	if s.Need != nil {
		out = append(out, shownValue{"need", s.Need.At, s.Need})
	}
	if s.Pane != nil {
		out = append(out, shownValue{"pane", s.Pane.At, s.Pane})
	}
	return out
}

// WithShown is figs with shown in the place of its table's count of rows, or
// after them where no figure is that table's.
func WithShown(figs []Figure, shown Figure) []Figure {
	out := slices.DeleteFunc(slices.Clone(figs), func(f Figure) bool { return f.Name == shown.Name && f.Of == shown.Of })
	return append(out, shown)
}
