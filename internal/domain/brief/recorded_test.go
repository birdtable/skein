package brief

import (
	"strings"
	"testing"
)

// An agent whose question the phase records is told so in its brief, word
// for word as the ask guard will say it, and not that AskUserQuestion is
// refused; an agent that may ask, with nothing recorded, gets no line.
//
// What it costs when this fails: the hub asks anyway expecting an answer,
// or waits on one that was never going to come.
func TestTheBriefSaysAQuestionIsRecorded(t *testing.T) {
	t.Parallel()
	got := Render(Input{Agent: "hub", Kind: "lead", MayAsk: true, Records: true})
	if !strings.Contains(got, "questions        AskUserQuestion is recorded in this phase, not asked. "+Recorded) || strings.Contains(got, "is refused") {
		t.Errorf("a recorded question's brief:\n%s", got)
	}
	if got := Render(Input{Agent: "hub", Kind: "lead", MayAsk: true}); strings.Contains(got, "AskUserQuestion") {
		t.Errorf("an agent that may ask has a questions line:\n%s", got)
	}
}
