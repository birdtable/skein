//go:build cgo

package store

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each session's last event of the kinds asked is read, up to the time
// asked and no later, with whether a tool event came after it by then and
// when the session's last tool event came. A session with tool events alone
// has a row with no kind. Only the runtime's own events count, and another
// fleet's are left out.
//
// What it costs when this fails: the past snapshot shows a state from after
// the moment asked about, or status shows an answered question, or a wait
// the list still holds after the agent went back to work, as waiting.
func TestEachSessionsLastHookEventIsReadUpToATime(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	at := at0(t)
	put := func(id, project, session, src, kind string, mins int, data map[string]any) {
		t.Helper()
		e := spec.SpoolEvent{ID: id, TS: at.Add(time.Duration(mins) * time.Minute), Project: project, Agent: "hub",
			Session: session, Kind: kind, Src: src, Data: data}
		if err := w.PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	put("a", "acme", "s1", "hook", "turn.start", 1, nil)
	put("b", "acme", "s1", "hook", "attention", 2, map[string]any{"why": "question"})
	put("c", "acme", "s1", "hook", "tool.after", 3, nil)
	put("d", "acme", "s1", "hook", "turn.end", 5, nil)
	put("e", "acme", "s2", "hook", "turn.start", 1, nil)
	put("f", "acme", "s2", "forge", "turn.end", 4, nil)
	put("g", "tidy", "s1", "hook", "turn.end", 4, nil)
	put("h", "acme", "s3", "hook", "tool.after", 2, nil)

	read := func(mins int, sessions ...string) []spec.LastHook {
		t.Helper()
		got, err := w.LastHooks(t.Context(), spec.LastHooksAsk{Project: "acme", Sessions: sessions, From: at,
			To: at.Add(time.Duration(mins) * time.Minute), Kinds: []string{"turn.start", "turn.end", "attention"}, After: []string{"tool.after"}})
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			got[i].At, got[i].Tool = got[i].At.UTC(), got[i].Tool.UTC()
		}
		return got
	}
	minute := func(mins int) time.Time { return at.Add(time.Duration(mins) * time.Minute).UTC() }
	hook := func(session, kind, why string, mins int, after bool, tool time.Time) spec.LastHook {
		return spec.LastHook{Session: session, Agent: "hub", Kind: kind, Why: why, At: minute(mins), After: after, Tool: tool}
	}
	s2 := hook("s2", "turn.start", "", 1, false, time.Time{})
	s3 := spec.LastHook{Session: "s3", Agent: "hub", Tool: minute(2)}
	for _, c := range []struct {
		name string
		got  []spec.LastHook
		want []spec.LastHook
	}{
		{"before the tool ran", read(2), []spec.LastHook{hook("s1", "attention", "question", 2, false, time.Time{}), s2, s3}},
		{"after it", read(4), []spec.LastHook{hook("s1", "attention", "question", 2, true, minute(3)), s2, s3}},
		{"after the turn ended", read(9), []spec.LastHook{hook("s1", "turn.end", "", 5, false, minute(3)), s2, s3}},
		{"one session asked", read(9, "s2"), []spec.LastHook{s2}},
		{"a session with tool events alone", read(9, "s3"), []spec.LastHook{s3}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, c.got, c.want)
		}
	}
}
