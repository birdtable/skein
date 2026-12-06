package spec

import (
	"encoding/json"
	"testing"
	"time"
)

// A zero Reply says nothing and lets the event pass: a hook that decided
// nothing writes no refusal, no wake and no block, and exits 0.
//
// What it costs when this fails: a hook that meant to stay out of the way
// refuses a tool call or holds a stop.
func TestAZeroReplyLetsTheEventPass(t *testing.T) {
	var r Reply
	if r.Deny != "" || r.StopBlock != "" || r.Wake != "" || r.Exit != 0 || r.Brief != "" || r.Context != "" || r.Watch != nil {
		t.Errorf("a zero reply says %+v", r)
	}
}

// An outside call is an Edge: its kind is skein.edge.<adapter>.<op>, its
// outcome one of ok, failed and refused, and its JSON the form the spool
// carries, with bytes not counted left out, never 0.
//
// What it costs when this fails: the events a cost line and the view read
// for an outside call are named two ways, or an unread byte count reads 0.
func TestEdge(t *testing.T) {
	if got := Kind("git", "fetch"); got != "skein.edge.git.fetch" {
		t.Errorf("Kind: %q", got)
	}
	in := int64(512)
	e := Edge{Adapter: "forge", Op: "issue", Target: "api.example.com", Start: time.Date(2026, 11, 1, 14, 2, 0, 0, time.UTC),
		Duration: 1500 * time.Millisecond, BytesIn: &in, Outcome: OutcomeFailed, Reason: "timeout"}
	if e.Kind() != "skein.edge.forge.issue" {
		t.Errorf("an edge's kind: %q", e.Kind())
	}
	b, err := json.Marshal(e)
	want := `{"adapter":"forge","op":"issue","target":"api.example.com","start":"2026-11-01T14:02:00Z","duration_ns":1500000000,"bytes_in":512,"outcome":"failed","reason":"timeout"}`
	if err != nil || string(b) != want {
		t.Fatalf("JSON:\n%s\nwant:\n%s (%v)", b, want, err)
	}
	var back Edge
	if err := json.Unmarshal(b, &back); err != nil || back.Kind() != e.Kind() || *back.BytesIn != 512 || back.BytesOut != nil || back.Duration != e.Duration {
		t.Errorf("read back: %+v %v", back, err)
	}
	for o, ok := range map[Outcome]bool{OutcomeOK: true, OutcomeFailed: true, OutcomeRefused: true, "": false, "denied": false} {
		if o.Valid() != ok {
			t.Errorf("%q valid: %v", o, o.Valid())
		}
	}
}
