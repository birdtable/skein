package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

var (
	since = time.Date(2026, 10, 20, 18, 0, 0, 0, time.UTC)
	now   = time.Date(2026, 10, 21, 7, 30, 0, 0, time.UTC)
)

func at(h, m int) time.Time { return time.Date(2026, 10, 21, h, m, 0, 0, time.UTC) }

// The binary wires the reader (cmd/internal/wire/wire_transcript.go).
func init() { //nolint:gochecknoinits // as the binary does
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterVerdicts(runlog.Reader)
}

func e(t time.Time, agent, kind string, data map[string]any) spec.SpoolEvent {
	return spec.SpoolEvent{V: 1, TS: t, Project: "acme", Agent: agent, Kind: kind, Src: "hook", Data: data}
}

// night is a made-up night of the acme fleet: run logs, one E2E
// transcript, and the spool's events.
func night(t *testing.T) Inputs {
	t.Helper()
	fh, err := os.Open("testdata/e2e.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	p := transcript.NewParser("testdata/e2e.jsonl")
	if err := p.Feed(fh); err != nil {
		t.Fatal(err)
	}
	e2e := spanOf(p.File(), "s-e2e")
	return Inputs{
		Project: "acme", Since: since, Now: now,
		Held: []Held{{Agent: "hub"}, {Agent: "builder-2", Count: 2, Since: at(6, 40)}}, Unsent: map[string]time.Time{"builder-3": at(7, 25)},
		PastLimit: map[string]int{"builder-2": 1}, LedgerRead: true,
		Questions: Questions{
			Decided: []Item{{At: at(2, 10), Agent: "builder-2", What: "answered by shop-lead: builder-2|ask|2026-10-21T01:30:00Z"}},
			Open:    []Item{{At: at(3, 0), Agent: "builder-3", What: "builder-3 asks which schema to keep (--decides builder-3|ask|2026-10-21T03:00:00Z)"}},
		},
		Agents: []Agent{
			{Name: "hub", Kind: "lead", Parent: "operator", State: contract.Idle},
			{Name: "shop-lead", Kind: "lead", Parent: "hub", State: contract.Idle},
			{Name: "builder-2", Kind: "builder", Parent: "shop-lead", State: contract.WaitingOnYou, Note: "permission prompt",
				ConfigFields: []string{"context (restart, resume)"}},
			{Name: "builder-3", Kind: "builder", Parent: "shop-lead", State: contract.StoppedUnexpectedly},
			{Name: "e2e", Kind: "e2e", Parent: "shop-lead", State: contract.Idle},
		},
		Spans: map[string]spec.ReportAgent{"e2e": e2e},
		Logs: map[string]string{
			"docs/runs/shop/2026-10-20.md": "E2E (e2e): waiting shop#41 — the box is busy\nE2E (e2e): proven shop#40 at 1a2b3c4 — checkout, 14 steps\n",
			"docs/runs/shop/2026-10-21.md": "- 03:12 E2E (e2e): proven shop#41 at 3f2a9c1 — checkout, 14 steps\nE2E (e2e): waiting shop#44 — needs the staging seed\n",
			"docs/runs/2026-10-01.md":      "E2E (e2e): failed shop#1 at aaaaaaa — long ago\n",
		},
		Events: spec.SpoolRead{Events: []spec.SpoolEvent{
			e(at(0, 5), "builder-3", spec.SpoolSessionStart, map[string]any{"source": "startup", "config": "3f2a9c1d0e4b"}),
			e(at(0, 40), "builder-3", spec.SpoolTurnError, map[string]any{"error": "rate_limit"}),
			e(at(1, 0), "builder-2", spec.SpoolSessionStart, map[string]any{"source": "startup", "config": "3f2a9c1d0e4b"}),
			e(at(1, 20), "builder-2", spec.SpoolGuardDecision, map[string]any{"guard": "gate", "decision": "deny", "reason": "skein gate: the phase is paused (ruling 12)"}),
			e(at(1, 25), "builder-2", spec.SpoolGuardDecision, map[string]any{"guard": "gate", "decision": "deny", "reason": "skein gate: the phase is paused (ruling 12)"}),
			e(at(1, 30), "builder-2", spec.SpoolGuardDecision, map[string]any{"guard": "gate", "decision": "allow"}),
			e(at(2, 0), "builder-2", spec.SpoolSessionStart, map[string]any{"source": "compact", "config": "3f2a9c1d0e4b"}),
			e(at(2, 10), "builder-2", spec.SpoolSessionStart, map[string]any{"source": "resume", "config": "9c1d044e7f21"}),
			e(at(2, 40), "shop-lead", spec.SpoolNotified, map[string]any{"finding": "stalled", "since": "x", "detail": "an instruction from hub, then no tool step and no message", "to": "hub"}),
			e(at(2, 40), "shop-lead", spec.SpoolNotified, map[string]any{"finding": "stalled", "since": "x", "detail": "an instruction from hub, then no tool step and no message", "to": "ntfy"}),
			e(at(2, 50), "hub", spec.SpoolMessageSent, map[string]any{"to": "shop-lead [ref]", "text": "Not blocked: it is waiting on a build"}),
			e(at(3, 30), "shop-lead", spec.SpoolNotified, map[string]any{"finding": "stalled", "since": "y", "detail": "an instruction from hub, then no tool step and no message", "to": "hub"}),
			e(at(3, 35), "hub", spec.SpoolMessageSent, map[string]any{"to": "shop-lead"}),
			e(at(4, 30), "shop-lead", spec.SpoolNotified, map[string]any{"finding": "stalled", "since": "z", "detail": "an instruction from hub, then no tool step and no message", "to": "hub"}),
			e(at(3, 0), "builder-3", spec.SpoolQueueHeld, map[string]any{"why": "cap 6 reached"}),
			e(at(3, 1), "builder-3", spec.SpoolQueueHeld, nil),
			e(at(3, 25), "builder-3", spec.SpoolQueueAdmitted, nil),
			e(at(4, 0), "e2e", spec.SpoolQueueHeld, map[string]any{"why": "the heavy-test slot is held by builder-2"}),
			e(at(4, 0), "e2e", spec.SpoolSample, map[string]any{"footprint": float64(400 << 20)}),
			e(at(5, 0), "e2e", spec.SpoolSample, map[string]any{"footprint": float64(600 << 20)}),
			{TS: at(1, 40), Agent: "hub", Kind: spec.SpoolGuardDecision, ConfigVer: "9c1d044e7f21", Data: map[string]any{"guard": "ask", "decision": "allow", "phase": "night", "use_id": "toolu_7"}},
			e(at(1, 46), "hub", spec.SpoolToolAfter, map[string]any{"tool": "AskUserQuestion", "use_id": "toolu_7"}),
			{TS: at(6, 0), Agent: "hub", Kind: spec.SpoolGuardDecision, ConfigVer: "9c1d044e7f21", Data: map[string]any{"guard": "ask", "decision": "allow", "phase": "night", "use_id": "toolu_8"}},
		}, Torn: 1},
		Findings: []watch.Finding{{Agent: "builder-2", Kind: watch.WaitingPermission, Since: at(6, 48), Lead: "shop-lead", Operator: true, Detail: "permission prompt"}},
		Fields: func(agent, _, _ string) []string {
			if agent == "builder-2" {
				return []string{"context (restart, resume)"}
			}
			return nil
		},
	}
}

// The morning report over a made-up night: needs-you first with its
// minutes, E2E's proof of record with a later verdict replacing an earlier,
// then failures, stalls, refusals, restarts with their hashes, tokens and
// RAM per role and queue waits, as a golden Markdown file and a golden JSON
// one.
//
// What it costs when this fails: the operator reads twenty logs to find the
// one agent that waited all night on a yes.
func TestGoldenMorningReport(t *testing.T) {
	r := Build(night(t))
	md := Markdown(r)
	golden(t, "night.md", md)
	b, _ := json.MarshalIndent(r, "", "  ")
	golden(t, "night.json", string(b)+"\n")

	if !strings.HasPrefix(md, "# acme, 20 Oct 18:00 +00:00 to 21 Oct 07:30 +00:00\n\n## Decided\n\n- 02:10 builder-2: answered by shop-lead") {
		t.Errorf("the report does not lead with what was decided without the operator:\n%s", md[:200])
	}
	if !strings.Contains(md, "## Open questions\n\n- 03:00 builder-3: builder-3 asks which schema to keep (--decides builder-3|ask|2026-10-21T03:00:00Z)\n\n## Needs you: 1 item, about 2 minutes") {
		t.Errorf("the open questions do not come before what needs the operator:\n%s", md[:600])
	}
	if len(r.E2E.Proven) != 3 || r.E2E.Proven[0].Subject != "shop#41" || r.E2E.Proven[0].SHA != "3f2a9c1" || r.E2E.Proven[2].Subject != "shop#43" {
		t.Errorf("proven: %+v", r.E2E.Proven)
	}
	if len(r.E2E.Failed) != 1 || r.E2E.Failed[0].Subject != "shop#42" || r.E2E.Failed[0].At.IsZero() {
		t.Errorf("failed, read from the e2e role's message: %+v", r.E2E.Failed)
	}
	if len(r.E2E.Waiting) != 1 || r.E2E.Waiting[0].Subject != "shop#44" {
		t.Errorf("waiting: %+v", r.E2E.Waiting)
	}
	if len(r.Restarts) != 1 || r.Restarts[0].From != "3f2a9c1d0e4b" || r.Restarts[0].To != "9c1d044e7f21" {
		t.Errorf("restarts: %+v", r.Restarts)
	}
	if len(r.Refusals) != 1 || r.Refusals[0].Count != 2 {
		t.Errorf("refusals: %+v", r.Refusals)
	}
	var e2e Role
	for _, x := range r.Roles {
		if x.Role == "e2e" {
			e2e = x
		}
	}
	if e2e.Tokens.CacheRead != 50000 || e2e.RAMPeak == nil || *e2e.RAMPeak != 600<<20 {
		t.Errorf("the e2e role, its night only: %+v", e2e)
	}
	if len(r.QueueWaits) != 2 || r.QueueWaits[0].Admitted == nil || r.QueueWaits[1].Admitted != nil {
		t.Errorf("queue: %+v", r.QueueWaits)
	}
}

// A night with nothing read says so in every section, never an empty
// "all fine".
func TestAnEmptyNightSaysWhatWasNotRead(t *testing.T) {
	r := Build(Inputs{Project: "acme", Since: since, Now: now, EventsErr: "the state folder could not be read", LogsErr: []string{"skein.toml has no [runs]"},
		Agents: []Agent{{Name: "hub", Kind: "lead", State: contract.Unknown}}, SpansErr: "skein-engine is not up"})
	md := Markdown(r)
	for _, want := range []string{"Needs you: 0 items, about 0 minutes", "Nothing.", "No verdict in the run logs", "## Not read", "skein-engine's events: the state folder", "the run logs: skein.toml has no [runs]", "RAM per role: no resource sample", "| lead | hub (tokens unread: hub) | 0 |", "sessions, tokens and wakes: the Engine's rows were not read: skein-engine is not up"} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (make goldens writes it)", err)
	}
	if got != string(want) {
		t.Errorf("%s is not what is printed now (make goldens writes it again):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// An agent at Claude's trust dialog is one item for the operator,
// under Needs you, and no stall; a stall names its agent once.
//
// What it costs when this fails: the morning report lists one dialog
// twice, the second time as a stall a person goes looking into, and every
// stall reads "builder: still builder ...".
func TestTheTrustDialogIsListedOnceUnderNeedsYou(t *testing.T) {
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Findings: []watch.Finding{
		{Agent: "builder", Kind: watch.WaitingTrust, Operator: true, Detail: "trust this folder: /box/acme/repos/shop"},
		{Agent: "hub", Kind: watch.Stalled, Since: at(7, 0)},
	}})
	if len(r.NeedsYou) != 1 || r.NeedsYou[0].Kind != watch.WaitingTrust {
		t.Errorf("needs you: %+v", r.NeedsYou)
	}
	if len(r.Stalls) != 1 || r.Stalls[0].Agent != "hub" || r.Stalls[0].What != "still "+watch.Stalled+" for 30m" {
		t.Errorf("stalls: %+v", r.Stalls)
	}
}

// A session whose transcript the Engine could not read for its messages is
// named under unread with its agent, and its agent's session count says so:
// a verdict in it is unseen, never a session that sent none.
//
// What it costs when this fails: a failed proof sent from a session whose
// transcript went is silently missing from the report.
func TestUnreadSessionNamed(t *testing.T) {
	t.Parallel()
	in := night(t)
	in.Agents = append(in.Agents, Agent{Name: "e2e-2", Kind: "e2e", Parent: "shop-lead", State: contract.Idle})
	in.Spans["e2e-2"] = spec.ReportAgent{Agent: "e2e-2", Sessions: []spec.ReportSession{
		{ID: "s-gone", Started: at(1, 0), SentUnread: "open gone.jsonl: no such file or directory"},
		{ID: "s-here", Started: at(4, 0), Sent: []spec.ReportSent{}},
	}}
	r := Build(in)
	if !slices.Contains(r.Unread, "session s-gone of e2e-2: its messages were not read for verdicts: open gone.jsonl: no such file or directory") {
		t.Errorf("unread %q, want the session of e2e-2 whose messages could not be read", r.Unread)
	}
	i := slices.IndexFunc(r.Spans, func(s Span) bool { return s.Agent == "e2e-2" })
	if i < 0 || r.Spans[i].Sessions != 2 || r.Spans[i].SessionsUnread != 1 {
		t.Errorf("spans %+v, want e2e-2 with 2 sessions, 1 unread", r.Spans)
	}
	if md := Markdown(r); !strings.Contains(md, "| e2e-2 | 2 (1 unread) |") {
		t.Errorf("the Markdown does not count the unread session:\n%s", md)
	}
}

// A run log's line that opens as an E2E verdict and does not read as
// one is named among what the report did not read, with its log, so a
// proof written wrong is seen, never dropped.
//
// What it costs when this fails: "E2E (e2e): proved shop#41" is no verdict,
// and the report says nothing of it.
func TestARejectedVerdictLineIsSaidUnread(t *testing.T) {
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Logs: map[string]string{"docs/runs/2026-10-21.md": "E2E (e2e): proven shop#40 at 3f2a9c1\nE2E (e2e): proved shop#41\nE2E (e2e): maybe shop#42\n"}})
	if len(r.E2E.Proven) != 1 || !slices.Contains(r.Unread, "2 lines of docs/runs/2026-10-21.md open as an E2E verdict and do not read as one") {
		t.Errorf("proven %+v, unread %q", r.E2E.Proven, r.Unread)
	}
}

// One night had three failed verdicts, on hyphenated
// subjects, and the report said "Failures: None". Each reads whole, and a
// failed one is under Failures, a waiting one in the E2E count.
//
// What it costs when this fails: the operator reads "Failures: None" beside
// three failed proofs.
func TestFailedVerdictsOnHyphenatedSubjectsAreFailuresAndNeedsYouIsUnchanged(t *testing.T) {
	in := Inputs{Project: "acme", Since: since, Now: now, Logs: map[string]string{"docs/runs/2026-10-21.md": strings.Join([]string{
		"E2E (e2e): failed acme-web#471 response shape — the list drops a row",
		"E2E (e2e): failed builder-adapter#60 at 3f2a9c1 — token refresh",
		"E2E (e2e): failed shop-service#120 at 3f2a9c1-- the seed is stale",
		"E2E (e2e): proven acme-catalog-api#255 at 77aa001 —checkout, 14 steps",
		"E2E (e2e): waiting acme-label-api#82 the box is busy",
	}, "\n") + "\n"}}
	r := Build(in)
	var failed []string
	for _, v := range r.E2E.Failed {
		failed = append(failed, v.Subject)
	}
	if want := []string{"acme-web#471", "builder-adapter#60", "shop-service#120"}; !slices.Equal(failed, want) {
		t.Errorf("failed subjects %v, want %v", failed, want)
	}
	if len(r.E2E.Proven) != 1 || r.E2E.Proven[0].Subject != "acme-catalog-api#255" || r.E2E.Proven[0].SHA != "77aa001" || r.E2E.Proven[0].Note != "checkout, 14 steps" {
		t.Errorf("proven: %+v", r.E2E.Proven)
	}
	if len(r.E2E.Waiting) != 1 || r.E2E.Waiting[0].Subject != "acme-label-api#82" || r.E2E.Waiting[0].Note != "the box is busy" {
		t.Errorf("waiting: %+v", r.E2E.Waiting)
	}
	if len(r.Failures) != 3 || !strings.Contains(r.Failures[0].What, "failed E2E acme-web#471") || !strings.Contains(r.Failures[0].What, "(10 min)") {
		t.Errorf("failures: %+v", r.Failures)
	}
	if md := Markdown(r); !strings.Contains(md, "## Needs you: 0 items") || !strings.Contains(md, "waiting for E2E 1 (1 min)") {
		t.Errorf("Needs you stays as NeedFor gives it, and the waiting count has its minutes:\n%s", md)
	}
}

// The report counts the stall notices each lead was told, the replies, and those saying "not
// blocked". A reply whose text the spool did not keep is unread, never "not blocked", since an
// unread reply is not a no; a notice to a channel that is no roster agent is no lead's; a notice
// nobody answered is a notice only.
//
// What it costs when this fails: the stall detector's false alarms cannot be told from its
// true ones, so nobody can tell whether a change to it helped.
func TestTheReportCountsStallNoticesAndTheLeadsNotBlockedReplies(t *testing.T) {
	r := Build(night(t))
	want := []StallNotices{{Lead: "hub", Notices: 3, Answered: 2, NotBlocked: 1, Unread: 1}}
	if !slices.Equal(r.StallNotices, want) {
		t.Errorf("stall notices: %+v; want %+v", r.StallNotices, want)
	}
	md := Markdown(r)
	if !strings.Contains(md, "- hub: 3 notices, 2 answered, 1 \"not blocked\", 1 reply unread\n") {
		t.Errorf("the Markdown does not say it:\n%s", md)
	}
}

// With no verdict reader wired the report reads no verdict and says so: none is never 0 proven.
func TestAReportWithNoVerdictReaderSaysItReadNone(t *testing.T) { //nolint:paralleltest // serial: it unwires the build's verdict reader, which the other tests read
	t.Cleanup(spec.RegisterVerdicts(nil))
	since := time.Date(2026, 10, 21, 22, 0, 0, 0, time.UTC)
	r := Build(Inputs{Project: "acme", Since: since, Now: since.Add(10 * time.Hour),
		Logs: map[string]string{"docs/runs/2026-10-21.md": "E2E (e2e): proven shop#40 at 3f2a9c1\n"}})
	if len(r.E2E.Proven) != 0 || !slices.Contains(r.Unread, "the E2E verdicts: the E2E verdict reader: not registered") {
		t.Errorf("proven %v, unread %q: want none proven and the reader said missing", r.E2E.Proven, r.Unread)
	}
}

// Needs you is contract.NeedFor's whole rule, as the view reads it: a start
// a guard holds that only a person lifts, a stalled slot and the Engine
// down are listed, and a start behind its lead, the cap, the phase or an
// account is not.
//
// What it costs when this fails: the report says nothing needs the operator
// while the app says the disk is full or every tool call is refused.
func TestNeedsYouReadsTheWholeRule(t *testing.T) {
	t.Parallel()
	queued := func(name, heldBy string) Agent {
		return Agent{Name: name, State: contract.Queued, HeldBy: heldBy, Why: "queued: " + heldBy}
	}
	r := Build(Inputs{
		Project: "acme", Since: since, Now: now, EngineDown: true,
		Agents: []Agent{
			queued("builder-1", "disk"), queued("builder-2", "queue"), queued("builder-6", "cap"), queued("builder-3", "phase"),
			queued("builder-4", "account"), queued("builder-5", ""),
			{Name: "e2e", State: contract.Working},
		},
		Findings: []watch.Finding{{Agent: "e2e", Kind: watch.SlotStalled, Since: at(6, 0), Operator: true, Detail: "no CPU time"}},
	})
	var got []string
	for _, n := range r.NeedsYou {
		got = append(got, n.Agent+"|"+n.Kind)
		if n.Minutes == 0 {
			t.Errorf("%s %s has no review minutes", n.Agent, n.Kind)
		}
	}
	want := []string{
		"|" + string(contract.NeedEngine),
		"builder-1|" + string(contract.NeedGuard),
		"e2e|" + watch.SlotStalled,
	}
	if !slices.Equal(got, want) {
		t.Errorf("needs you %q, want %q", got, want)
	}
}
