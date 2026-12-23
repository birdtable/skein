package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fleetAt sets up acme's hub, busy in its own folder and started on an
// older config, and shop-lead, waiting on a permission, through the
// records (the fake claude's list fails) and the rows skein-engine answers
// with. It returns the hub's old hash.
func fleetAt(t *testing.T, now time.Time) string {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	sessions := filepath.Join(home, "sessions")
	_ = os.MkdirAll(sessions, 0o700)
	hub := filepath.Join(envDirs(t).Data, "acme", "agents", "hub")
	lead := filepath.Join(envDirs(t).Data, "acme", "agents", "shop-lead")
	_ = os.MkdirAll(hub, 0o700)
	_ = os.MkdirAll(lead, 0o700)
	tr, err := rostertree.Load(rostertree.Paths{Roster: "../../app/rostertree/testdata/acme.toml"})
	if err != nil {
		t.Fatal(err)
	}
	old, _ := tr.Resolve("hub")
	old.Summary = "an older line"
	old.Hash = "0123456789ab"
	if err := startconfig.Record(t.Context(), envDirs(t), old); err != nil {
		t.Fatal(err)
	}
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "hub", SessionID: "s-hub", Config: old.Hash, At: now}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(sessions, "101.json"), []byte(`{"pid":101,"cwd":`+strconv.Quote(hub)+`,"sessionId":"s-hub","status":"busy","procStart":"a"}`), 0o600)
	_ = os.WriteFile(filepath.Join(sessions, "102.json"), []byte(`{"pid":102,"cwd":`+strconv.Quote(lead)+`,"sessionId":"s-lead","status":"waiting","waitingFor":"permission prompt","procStart":"b"}`), 0o600)
	swap(t, &proc.StartOf, func(pid int) (string, error) { return map[int]string{101: "a", 102: "b"}[pid], nil })
	rows := engineReads{events: []spec.SpoolEvent{
		// oldest first, as the Engine returns them
		{ID: "q.guard.decision.3", TS: now.Add(-5 * time.Hour), Project: "acme", Agent: "hub", Session: "s-hub", Kind: event.GuardDecision, Src: "hook", Data: map[string]any{"guard": "gate", "decision": "deny", "reason": "skein gate: paused"}},
		{ID: "q.attention.1", TS: now.Add(-40 * time.Minute), Project: "acme", Agent: "shop-lead", Session: "s-lead", Kind: event.Attention, Src: "hook", Data: map[string]any{"why": "permission"}},
		{ID: "q.tool.before.1", TS: now.Add(-30 * time.Minute), Project: "acme", Agent: "hub", Session: "s-hub", Kind: event.ToolBefore, Src: "hook", Data: map[string]any{"tool": "Bash", "target": "make e2e"}},
	}, hooks: []spec.LastHook{{Session: "s-lead", Agent: "shop-lead", Kind: contract.HookAttention, Why: "permission", At: now.Add(-40 * time.Minute)}}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return rows })
	return old.Hash
}

// status marks a running agent whose config changed since its start, with
// the fields and what each takes: a restart, or a resume.
//
// What it costs when this fails: a new context limit lands in skein.toml
// and nobody can tell which of twenty agents still runs the old one.
func TestStatusMarksAnAgentOnAnOlderConfig(t *testing.T) {
	now := time.Now()
	old := fleetAt(t, now)
	out, code := capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	})
	if code != ending.Code(ending.Failed) { // fleetAt's list fails, so its records answer (failed, unread)
		t.Fatalf("exit %d\n%s", code, out)
	}
	var r StatusReport
	_ = json.Unmarshal([]byte(out), &r)
	hub := r.Agents[0]
	if hub.Config == nil || !hub.Config.Changed() || hub.Config.Started != old || strings.Join(hub.Config.Fields(), ",") != "summary (next compaction)" {
		t.Errorf("%+v", hub.Config)
	}
	out, _ = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml"}) })
	says(t, "status", out, "config changed since its start (0123456 → ", "summary (next compaction)")
}

// The morning report through the command: Markdown leading with what needs
// the operator, and --json, over the fleet the fixtures hold; a --since
// that is no time is bad usage. shop-lead's wait is a permission, as its
// last hook event says, since the hook events come first (#249).
func TestTheMorningReportCommand(t *testing.T) {
	now := time.Now()
	fleetAt(t, now)
	// The report asks for the event rows of a fleet with a database.
	db, err := envDirs(t).FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(db), 0o700), os.WriteFile(db, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	swap(t, &reportNow, func() time.Time { return now })
	out, code := capture(t, func() int {
		return MorningReport(envDirs(t), ReportOptions{File: "../../app/rostertree/testdata/acme.toml", Since: "12h"})
	})
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	says(t, "the report", out, "# acme, ", "## Needs you: 1 item", "shop-lead waiting on permission for 40m", "hub: still silent for 30m: working, and nothing since: Bash make e2e",
		"gate, hub: 1 refusal", "the run logs: acme.toml has no [runs]")
	if i, j := strings.Index(out, "Needs you"), strings.Index(out, "What E2E proved"); i < 0 || j < i {
		t.Error("needs you does not lead")
	}
	out, code = capture(t, func() int {
		return MorningReport(envDirs(t), ReportOptions{File: "../../app/rostertree/testdata/acme.toml", Since: "12h", JSON: true})
	})
	var r map[string]any
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || r["reviewMinutes"].(float64) < 1 {
		t.Errorf("exit %d %v\n%s", code, err, out)
	}
	// --check judges the night: acme's has an agent waiting and counts it
	// could not read, so it is never 0, and --json says why.
	out, code = capture(t, func() int {
		return MorningReport(envDirs(t), ReportOptions{File: "../../app/rostertree/testdata/acme.toml", Since: "12h", Check: true, JSON: true})
	})
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || code == 0 || v["clean"] != false || float64(code) != v["code"].(float64) {
		t.Errorf("--check: exit %d %v\n%s", code, err, out)
	}
	if _, code := capture(t, func() int { return MorningReport(envDirs(t), ReportOptions{File: "x.toml", Since: "soon"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("--since soon: exit %d", code)
	}
	if _, code := capture(t, func() int {
		return MorningReport(envDirs(t), ReportOptions{File: filepath.Join(t.TempDir(), "x.toml")})
	}); code != ending.Code(ending.NotReady) {
		t.Errorf("a missing roster: exit %d", code)
	}
}

// A watch round tells shop-lead's lead (the hub, through its inbox) once,
// as the fleet's notices remember: a second round sends nothing new. The
// operator, a person, is told only where the roster's [notify] routes it,
// and acme's routes nothing, so the notifier, a fake, is sent nothing,
// though the wait is past wait_after. The wait is a permission, by its hook
// event (#249).
func TestAWatchRoundTellsTheLeadOnceAndNoPersonWithoutARoute(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	now := time.Now()
	fleetAt(t, now)
	fake := &nfake.Fake{}
	sent, err := WatchRound(context.Background(), envDirs(t), "../../app/rostertree/testdata/acme.toml", fake, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(fake.Sent) != 0 {
		t.Errorf("%+v %+v", sent, fake.Sent)
	}
	notes, mark, _ := inbox.Held(envDirs(t), "acme", "hub")
	_ = inbox.TakeTo(t.Context(), envDirs(t), "acme", "hub", mark)
	if len(notes) != 1 || !strings.Contains(notes[0].Text, "shop-lead waiting on permission") {
		t.Errorf("%+v", notes)
	}
	if again, _ := WatchRound(context.Background(), envDirs(t), "../../app/rostertree/testdata/acme.toml", fake, now.Add(time.Minute)); len(again) != 0 {
		t.Errorf("a second round sent %+v", again)
	}
	if _, err := WatchRound(context.Background(), envDirs(t), "missing.toml", fake, now); err == nil {
		t.Error("a missing roster")
	}
}

// A watch round hands back when a stall comes due: fleetAt's hub is
// busy with its last event, a tool step, 30 minutes old, so a round 20
// minutes ago finds no silence yet and comes due as stall_after passes, 15
// minutes ago, naming the hub; a round now, with the silence already found,
// comes due at no time.
//
// What it costs when this fails: the worker's rounds move on events, and a
// silence is the absence of one: the hub is told of at the next safety round,
// or never where that round is off.
func TestAWatchRoundHandsBackWhenAStallComesDue(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox and event source
	t.Cleanup(inbox.Register())
	now := time.Now()
	fleetAt(t, now)
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource {
		return lateRows{events: []spec.SpoolEvent{{ID: "q.tool.before.1", TS: now.Add(-30 * time.Minute), Project: "acme", Agent: "hub", Session: "s-hub",
			Kind: event.ToolBefore, Src: "hook", Data: map[string]any{"tool": "Bash", "target": "make e2e"}}}}
	}))
	f, err := rostertree.LoadRoster(envDirs(t), "../../app/rostertree/testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	st, code := ReadStatus(t.Context(), envDirs(t), f.Path())
	_, found, err := watchRound(t.Context(), f, roundStatus{report: st, ok: code == 0}, &nfake.Fake{}, now.Add(-20*time.Minute), nil)
	silences := func(g fleet) []spec.Clocked {
		return slices.DeleteFunc(g.clocks, func(c spec.Clocked) bool { return c.Rule != spec.ClockSilence })
	}
	if due := silences(found); err != nil || len(due) != 1 || due[0].Agent != "hub" || !due[0].At.Equal(now.Add(-15*time.Minute)) || due[0].Why != "hub reaches stall_after with no event" {
		t.Errorf("20 minutes ago: %+v %v, want the hub's silence alone at %s", due, err, now.Add(-15*time.Minute))
	}
	if !found.heard["hub"].Equal(now.Add(-30 * time.Minute)) {
		t.Errorf("the hub was last heard at %s, want 30 minutes ago", found.heard["hub"])
	}
	_, found, _ = watchRound(t.Context(), f, roundStatus{report: st, ok: code == 0}, &nfake.Fake{}, now, nil)
	if due := silences(found); len(due) != 0 {
		t.Errorf("a silence already found comes due again: %+v", due)
	}
}

// --since takes 18:00 (the last before now), a duration, a date or a date
// and time, and refuses a time after now or no time at all.
//
// What it costs when this fails: the report reads --since as a time after now, or as none, and covers the wrong window.
func TestParseSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 21, 7, 30, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"":                 time.Date(2026, 10, 20, 18, 0, 0, 0, time.UTC),
		"06:00":            time.Date(2026, 10, 21, 6, 0, 0, 0, time.UTC),
		"12h":              now.Add(-12 * time.Hour),
		"2026-10-20":       time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC),
		"2026-10-20T22:15": time.Date(2026, 10, 20, 22, 15, 0, 0, time.UTC),
	} {
		if got, err := ParseSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"soon", "2026-10-22", "-3h"} {
		if _, err := ParseSince(bad, now); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// --since across Amsterdam's clock change (25 Oct 2026, 03:00 CEST back to
// 02:00 CET): 18:00 is the wall time a person means, so the night is 14h30m
// long and not 13h30m, and 12h is twelve hours, not twelve on the clock.
//
// What it costs when this fails: the night after the change starts an hour
// early or late, and the report counts an hour that is not the operator's.
func TestParseSinceAcrossTheClockChange(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skipf("no zone database here: %v", err)
	}
	now := time.Date(2026, 10, 25, 7, 30, 0, 0, loc)
	got, err := ParseSince("18:00", now)
	if err != nil || !got.Equal(time.Date(2026, 10, 24, 16, 0, 0, 0, time.UTC)) || now.Sub(got) != 14*time.Hour+30*time.Minute {
		t.Errorf("18:00 before the change: %v (%v) %v", got, now.Sub(got), err)
	}
	if _, off := got.Zone(); off != 2*3600 {
		t.Errorf("18:00 on the 24th is CEST, +02:00: %v", got)
	}
	got, err = ParseSince("12h", now)
	if err != nil || now.Sub(got) != 12*time.Hour || got.Format("15:04 -07:00") != "20:30 +02:00" {
		t.Errorf("12h across the change: %v %v", got, err)
	}
	after := time.Date(2026, 10, 26, 7, 30, 0, 0, loc)
	got, err = ParseSince("18:00", after)
	if err != nil || after.Sub(got) != 13*time.Hour+30*time.Minute {
		t.Errorf("18:00 after the change: %v (%v) %v", got, after.Sub(got), err)
	}
}

// idleLeadFleet sets up acme's shop-lead idle at its prompt for 50 minutes
// and builder-2 idle under it, through the records (the fake claude's list
// fails), with shop-lead's idle_notice_after in the roster's own agent file
// when after is set. It returns the roster's path.
func idleLeadFleet(t *testing.T, now time.Time, leadStatus, after string) string {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	roster := t.TempDir()
	b, err := os.ReadFile("../../app/rostertree/testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(roster, "skein.toml")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if after != "" {
		_ = os.MkdirAll(filepath.Join(roster, "agents"), 0o700)
		if err := os.WriteFile(filepath.Join(roster, "agents", "shop-lead.toml"), []byte("idle_notice_after = \""+after+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sessions := filepath.Join(home, "sessions")
	_ = os.MkdirAll(sessions, 0o700)
	idleAt := now.Add(-50 * time.Minute).UnixMilli()
	for pid, a := range map[int]struct{ name, status string }{102: {"shop-lead", leadStatus}, 103: {"builder-2", "idle"}} {
		dir := filepath.Join(envDirs(t).Data, "acme", "agents", a.name)
		_ = os.MkdirAll(dir, 0o700)
		rec := fmt.Sprintf(`{"pid":%d,"cwd":%q,"sessionId":"s-%s","status":%q,"statusUpdatedAt":%d,"procStart":"p%d"}`, pid, dir, a.name, a.status, idleAt, pid)
		_ = os.WriteFile(filepath.Join(sessions, fmt.Sprintf("%d.json", pid)), []byte(rec), 0o600)
	}
	swap(t, &proc.StartOf, func(pid int) (string, error) { return fmt.Sprintf("p%d", pid), nil })
	return file
}

// #554 through the whole path: a lead idle 50 minutes at its prompt whose
// roster sets idle_notice_after = 45m, over an idle builder-2, is told to the
// agent it reports to once, in words that name the team and not ready work.
// The controls: no key in the roster, a lead that works, and a threshold not
// yet reached tell no one.
//
// What it costs when this fails: a lead sits idle over its team for the
// night, and the hub finds out at the morning read.
func TestAWatchRoundTellsOfALeadIdleOverItsTeam(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	now := time.Now()
	told := func() []string {
		var out []string
		notes, mark, _ := inbox.Held(envDirs(t), "acme", "hub")
		_ = inbox.TakeTo(t.Context(), envDirs(t), "acme", "hub", mark)
		for _, n := range notes {
			out = append(out, n.Text)
		}
		return out
	}
	file := idleLeadFleet(t, now, "idle", "45m")
	fake := &nfake.Fake{}
	if _, err := WatchRound(context.Background(), envDirs(t), file, fake, now); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range told() {
		if strings.Contains(n, "standing down") {
			got = append(got, n)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], "shop-lead idle with a team standing down for 50m: builder-2 idle") || strings.Contains(got[0], "ready") {
		t.Fatalf("%q", got)
	}
	if _, err := WatchRound(context.Background(), envDirs(t), file, fake, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, n := range told() {
		if strings.Contains(n, "standing down") {
			t.Errorf("a second round told it again: %q", n)
		}
	}

	for name, c := range map[string]struct{ status, after string }{
		"the roster has not opted in": {"idle", ""},
		"the lead works":              {"busy", "45m"},
		"the threshold is not met":    {"idle", "90m"},
	} {
		file := idleLeadFleet(t, now, c.status, c.after)
		if _, err := WatchRound(context.Background(), envDirs(t), file, &nfake.Fake{}, now); err != nil {
			t.Fatal(err)
		}
		for _, n := range told() {
			if strings.Contains(n, "standing down") {
				t.Errorf("%s: told %q", name, n)
			}
		}
	}
}

// #347 through the whole path: builder-2 idle 50 minutes at its prompt with
// nothing in its inbox, under shop-lead, whose roster sets idle_notice_after
// for builder-2 in its own agent file, is told to shop-lead once and not to
// the operator. A note waiting for it, or no key, tells no one.
//
// What it costs when this fails: an engineer idles over an empty inbox and
// the lead who could send the next job never hears of it.
func TestAWatchRoundTellsALeadOfAnIdleEngineer(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	now := time.Now()
	idleNotes := func() []string {
		var out []string
		notes, mark, _ := inbox.Held(envDirs(t), "acme", "shop-lead")
		_ = inbox.TakeTo(t.Context(), envDirs(t), "acme", "shop-lead", mark)
		for _, n := range notes {
			if strings.Contains(n.Text, "idle at its prompt") {
				out = append(out, n.Text)
			}
		}
		return out
	}
	set := func(file, after string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Join(filepath.Dir(file), "agents"), 0o700)
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), "agents", "builder-2.toml"), []byte("idle_notice_after = \""+after+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := idleLeadFleet(t, now, "busy", "")
	set(file, "30m")
	fake := &nfake.Fake{}
	if _, err := WatchRound(context.Background(), envDirs(t), file, fake, now); err != nil {
		t.Fatal(err)
	}
	got := idleNotes()
	if len(got) != 1 || !strings.Contains(got[0], "builder-2 idle at its prompt for 50m: no note waits in its inbox") {
		t.Fatalf("%q", got)
	}
	if len(fake.Sent) != 0 {
		for _, n := range fake.Sent {
			if strings.Contains(n.Title, "idle at its prompt") {
				t.Errorf("the operator was pushed: %+v", n)
			}
		}
	}
	if _, err := WatchRound(context.Background(), envDirs(t), file, fake, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if again := idleNotes(); len(again) != 0 {
		t.Errorf("a second round told it again: %q", again)
	}

	file = idleLeadFleet(t, now, "busy", "")
	set(file, "30m")
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder-2", inbox.Note{ID: "n1", At: now, From: "shop-lead", Text: "take #41"}); err != nil {
		t.Fatal(err)
	}
	if _, err := WatchRound(context.Background(), envDirs(t), file, &nfake.Fake{}, now); err != nil {
		t.Fatal(err)
	}
	if got := idleNotes(); len(got) != 0 {
		t.Errorf("a note waits for builder-2, and shop-lead was told it idles: %q", got)
	}
	file = idleLeadFleet(t, now, "busy", "")
	if _, err := WatchRound(context.Background(), envDirs(t), file, &nfake.Fake{}, now); err != nil {
		t.Fatal(err)
	}
	if got := idleNotes(); len(got) != 0 {
		t.Errorf("no key, and shop-lead was told: %q", got)
	}
}
