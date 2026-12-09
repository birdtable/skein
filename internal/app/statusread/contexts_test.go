package statusread

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// readings is an Engine that reads hub's mode and every last text, keeps
// what it was asked, or does not answer.
type readings struct {
	spec.EngineReads
	asked *spec.ContextsAsk
	err   error
}

func (r readings) Contexts(_ context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	*r.asked = q
	if r.err != nil {
		return nil, r.err
	}
	var out []spec.ContextReading
	for _, a := range q.Agents {
		if a.Agent == "hub" {
			out = append(out, spec.ContextReading{Agent: a.Agent, Mode: "bypassPermissions", LastText: "see #7"})
		}
	}
	return out, nil
}

// Every agent asked of has a reading: the Engine's, or, where it gave none
// or did not answer, one whose mode and last text are unread, saying why;
// a close's last text is asked by the binding's transcript, "" when the
// Engine does not answer.
//
// What it costs when this fails: the plan says no warning where it read
// no mode, or a close reads the transcript in the CLI's process again.
func TestEveryAgentAskedOfHasAReadingOrWhyNot(t *testing.T) {
	t.Parallel()
	var asked spec.ContextsAsk
	reads := func(r readings) func(string) spec.EngineReads { return func(string) spec.EngineReads { return r } }
	q := spec.ContextsAsk{Project: "acme", Agents: []spec.ContextAsk{{Agent: "hub", Mode: true}, {Agent: "builder-2", Mode: true}}}

	got := Readings(t.Context(), reads(readings{asked: &asked}), "/state", q)
	if got["hub"].Mode != "bypassPermissions" || got["hub"].ModeUnread != "" || got["builder-2"].Mode != "" || got["builder-2"].ModeUnread == "" {
		t.Errorf("readings: %+v", got)
	}
	down := Readings(t.Context(), reads(readings{asked: &asked, err: spec.ErrEngineDown}), "/state", q)
	if len(down) != 2 || !strings.Contains(down["hub"].ModeUnread, spec.ErrEngineDown.Error()) || down["hub"].Mode != "" {
		t.Errorf("with the Engine down: %+v", down)
	}

	if text := LastTextOf(t.Context(), reads(readings{asked: &asked}), "/state", "acme", "hub")("/home/a/.claude/projects/x/s1.jsonl"); text != "see #7" ||
		len(asked.Agents) != 1 || !asked.Agents[0].LastText || asked.Agents[0].Binding.Transcript != "/home/a/.claude/projects/x/s1.jsonl" {
		t.Errorf("last text %q, asked %+v", text, asked)
	}
	if text := LastTextOf(t.Context(), reads(readings{asked: &asked, err: spec.ErrEngineDown}), "/state", "acme", "hub")("/x.jsonl"); text != "" {
		t.Errorf("with the Engine down the last text is %q", text)
	}
}
