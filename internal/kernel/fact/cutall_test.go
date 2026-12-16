package fact

import (
	"reflect"
	"testing"
)

// A cut at many lines in one pass gives the parts a cut at each line in
// turn gives: every fact once, in its line's part, a session in the first
// and a message with its action's, or with the last part where its action
// is in none. EachLine names each fact a cut moves by its line.
//
// What it costs when this fails: a large transcript's first read, cut into
// puts in one pass, loses or doubles the facts at a cut, or a message lands
// in a round without its action's row.
func TestACutAtManyLinesIsTheCutsInTurn(t *testing.T) {
	t.Parallel()
	f := Facts{
		Sessions: []Session{{ID: "s"}},
		Calls:    []Call{{ID: "c1", Offset: 10}, {ID: "c2", Offset: 30}, {ID: "c3", Offset: 50}},
		Actions:  []Action{{ID: "a1", Call: "c1", Offset: 20}, {ID: "a2", Call: "c2", Offset: 40}, {ID: "a3", Call: "c3", Offset: 60}},
		Messages: []Message{{Action: "a3", To: "hub"}, {Action: "a1", To: "builder-2"}, {Action: "gone", To: "lead"}, {Action: "a2", To: "hub"}},
		Work:     []Work{{Ticket: "acme/skein#1", Offset: 30}, {Ticket: "acme/skein#2", Offset: 60}},
		Prompts:  []Prompt{{ID: "p1", Offset: 0}},
	}
	marks := []int64{20, 40, 60}
	var inTurn []Facts
	rest := f
	for _, m := range marks {
		before, after := rest.Cut(m)
		after.Sessions = nil
		inTurn, rest = append(inTurn, before), after
	}
	inTurn = append(inTurn, rest)
	if got := f.CutAll(marks); !reflect.DeepEqual(got, inTurn) {
		t.Errorf("one pass:\n%+v\nin turn:\n%+v", got, inTurn)
	}
	n := 0
	f.EachLine(func(line int64, fact any) {
		n++
		if m, ok := fact.(Message); ok && m.Action == "a2" && line != 40 {
			t.Errorf("a2's message is named at line %d, want its action's 40", line)
		}
	})
	if want := len(f.Lines()) + 3; n != want { // the messages whose action the facts hold
		t.Errorf("EachLine named %d facts, want %d", n, want)
	}
}
