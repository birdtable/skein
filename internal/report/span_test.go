package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// spanOf is what the Engine answers for one session, transcript f, over the
// night: its tokens in the night, and the messages it sent with their text,
// as the door reads them.
func spanOf(f *spec.TranscriptFile, id string) spec.ReportAgent {
	a := spec.ReportAgent{Agent: "e2e", Sessions: []spec.ReportSession{{ID: id, Started: since, Sent: []spec.ReportSent{}}}}
	from, to := since.Unix()/60, now.Unix()/60
	for m, v := range f.Minutes {
		if m >= from && m <= to {
			a.Input += v.Tokens.Input
			a.Output += v.Tokens.Output
			a.CacheRead += v.Tokens.CacheRead
			a.CacheWrite += v.Tokens.CacheWrite
		}
	}
	for _, s := range f.Sent {
		if text, ok := (transcript.Reader{}).SentText(f, s); ok && !s.At.Before(since) && !s.At.After(now) {
			a.Sessions[0].Sent = append(a.Sessions[0].Sent, spec.ReportSent{To: s.To, At: s.At, Text: text})
		}
	}
	return a
}

// An agent restarted twice in the span reports the sum of its three
// sessions' tokens and says three sessions, with every verdict each sent;
// an agent with one session is unchanged.
//
// What it costs when this fails: the report reads only the session an
// agent is bound to now, 1.4 M tokens against 204 M measured (B-606), and
// the verdicts its earlier sessions sent are gone.
func TestRestartedAgentSumsAllSessions(t *testing.T) {
	t.Parallel()
	in := Inputs{Project: "acme", Since: since, Now: now,
		Agents: []Agent{{Name: "builder-2", Kind: "builder", State: contract.Idle}, {Name: "hub", Kind: "lead", State: contract.Idle}},
		Spans: map[string]spec.ReportAgent{
			"builder-2": {Agent: "builder-2", Input: 60, Output: 6, CacheRead: 600, CacheWrite: 12, Sessions: []spec.ReportSession{
				{ID: "s1", Started: at(19-24, 0), Sent: []spec.ReportSent{{To: "hub", At: at(1, 0), Text: "E2E (builder-2): failed shop#7 at 1a2b3c4 — checkout"}}},
				{ID: "s2", Started: at(2, 0), Sent: []spec.ReportSent{}},
				{ID: "s3", Started: at(5, 0), Sent: []spec.ReportSent{{To: "hub", At: at(6, 0), Text: "E2E (builder-2): proven shop#8 at 5d6e7f8 — checkout"}}},
			}},
			"hub": {Agent: "hub", Input: 5, Output: 1, CacheRead: 50, CacheWrite: 2, Sessions: []spec.ReportSession{{ID: "h1", Started: since, Sent: []spec.ReportSent{}}}},
		}}
	r := Build(in)
	tokens := map[string]Tokens{}
	for _, x := range r.Roles {
		tokens[x.Role] = x.Tokens
	}
	if tokens["builder"] != (Tokens{Input: 60, Output: 6, CacheRead: 600, CacheWrite: 12}) || tokens["lead"] != (Tokens{Input: 5, Output: 1, CacheRead: 50, CacheWrite: 2}) {
		t.Errorf("tokens per role: %+v", tokens)
	}
	want := []Span{{Agent: "builder-2", Sessions: 3}, {Agent: "hub", Sessions: 1}}
	if !slices.Equal(r.Spans, want) {
		t.Errorf("spans %+v, want %+v", r.Spans, want)
	}
	if len(r.E2E.Failed) != 1 || r.E2E.Failed[0].Subject != "shop#7" || len(r.E2E.Proven) != 1 || r.E2E.Proven[0].Subject != "shop#8" {
		t.Errorf("the verdicts of both sessions that sent one: failed %+v, proven %+v", r.E2E.Failed, r.E2E.Proven)
	}
	if md := Markdown(r); !strings.Contains(md, "| builder-2 | 3 | 0 | 0 | - |") || !strings.Contains(md, "| hub | 1 | 0 | 0 | - |") {
		t.Errorf("the Markdown does not count the sessions:\n%s", md)
	}
}

// The report counts each agent's notes and wakes and the roster's wakes
// saved against one wake per note: a session started by held notes is one
// wake however many notes it took, and a session that took none is no
// wake. A call whose count was not read is said, never 0.
//
// What it costs when this fails: wake_window's saving is not measured
// (G-534), or a held note counted as its own wake reads as none saved.
func TestTheReportCountsNotesPerWake(t *testing.T) {
	t.Parallel()
	in := Inputs{Project: "acme", Since: since, Now: now,
		Agents: []Agent{{Name: "builder-2", Kind: "builder", State: contract.Idle}, {Name: "hub", Kind: "lead", State: contract.Idle}},
		Spans: map[string]spec.ReportAgent{
			"builder-2": {Agent: "builder-2", Notes: 7, Unread: 2, Sessions: []spec.ReportSession{
				{ID: "s1", Started: at(19-24, 0)},
				{ID: "s2", Started: at(2, 0), Woke: true},
				{ID: "s3", Started: at(5, 0), Woke: true},
			}},
			"hub": {Agent: "hub", Notes: 1, Sessions: []spec.ReportSession{{ID: "h1", Started: since}}},
		}}
	r := Build(in)
	want := []Span{{Agent: "builder-2", Sessions: 3, Notes: 7, Wakes: 2}, {Agent: "hub", Sessions: 1, Notes: 1}}
	if !slices.Equal(r.Spans, want) {
		t.Errorf("spans %+v, want %+v", r.Spans, want)
	}
	if r.Wakes == nil || *r.Wakes != (Wakes{Notes: 8, Wakes: 2, Saved: 6}) {
		t.Errorf("the roster's wakes %+v, want 8 notes, 2 wakes, 6 saved", r.Wakes)
	}
	if !slices.Contains(r.Unread, "2 calls of builder-2 with a token count unread, not counted") {
		t.Errorf("unread %q, want builder-2's unread calls", r.Unread)
	}
	md := Markdown(r)
	for _, w := range []string{"| builder-2 | 3 | 7 | 2 | 3.5 |", "| hub | 1 | 1 | 0 | - |", "8 notes woke 2 times: 6 wakes saved against one wake per note."} {
		if !strings.Contains(md, w) {
			t.Errorf("lacks %q:\n%s", w, md)
		}
	}
}
