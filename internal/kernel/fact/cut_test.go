package fact

import (
	"slices"
	"testing"
)

// #321: a note cut at a line is every fact once, those of lines before it
// first; a session goes with the first part and a message with its action,
// so each part is a round the index can commit alone.
//
// What it costs when this fails: a long transcript written in parts loses
// the facts at the cut, or a round fails its foreign keys at commit.
func TestCutKeepsEveryFactOnceAndAMessageWithItsAction(t *testing.T) {
	f := Facts{
		Sessions: []Session{{ID: "s"}},
		Calls:    []Call{{ID: "c1", Offset: 10}, {ID: "c2", Offset: 30}},
		Actions:  []Action{{ID: "a1", Call: "c1", Offset: 20}, {ID: "a2", Call: "c2", Offset: 40}},
		Messages: []Message{{Action: "a2", To: "hub"}, {Action: "a1", To: "builder-2"}},
		Work:     []Work{{Ticket: "acme/skein#1", Offset: 30}},
	}
	before, after := f.Cut(30)
	if len(before.Sessions) != 1 || len(after.Sessions) != 0 {
		t.Errorf("sessions: %d before, %d after", len(before.Sessions), len(after.Sessions))
	}
	if len(before.Calls) != 1 || before.Calls[0].ID != "c1" || len(after.Calls) != 1 || len(after.Work) != 1 || len(before.Work) != 0 {
		t.Errorf("cut at 30: before %+v, after %+v", before, after)
	}
	if len(before.Messages) != 1 || before.Messages[0].Action != "a1" || len(after.Messages) != 1 || after.Messages[0].Action != "a2" {
		t.Errorf("messages: before %+v, after %+v", before.Messages, after.Messages)
	}
	lines := f.Lines()
	slices.Sort(lines)
	if !slices.Equal(lines, []int64{10, 20, 30, 30, 40}) {
		t.Errorf("lines %v", lines)
	}
}

// #298: 2.1's facts are cut by their line too. A background's every state
// carries the line that started it, so its states stay in one part, in
// their order.
//
// What it costs when this fails: a background's launch written after its
// end, or a received message lost at a cut.
func TestCutKeepsSchema21FactsByTheirLine(t *testing.T) {
	f := Facts{
		Received:    []Received{{TextSum: "k1", Offset: 10}, {TextSum: "k2", Offset: 50}},
		Backgrounds: []Background{{Action: "a1", Status: "launched", Offset: 20}, {Action: "a1", Status: "completed", Offset: 20}},
		Starts:      []Start{{Offset: 0}, {Offset: 60}},
	}
	before, after := f.Cut(30)
	if len(before.Received) != 1 || len(after.Received) != 1 || len(before.Starts) != 1 || len(after.Starts) != 1 {
		t.Errorf("cut at 30: before %+v, after %+v", before, after)
	}
	if len(before.Backgrounds) != 2 || before.Backgrounds[1].Status != "completed" || len(after.Backgrounds) != 0 {
		t.Errorf("backgrounds: before %+v, after %+v", before.Backgrounds, after.Backgrounds)
	}
	if lines := f.Lines(); len(lines) != 6 {
		t.Errorf("lines %v", lines)
	}
}
