package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A seat's hook events over 70 minutes, through a watch round every five
// minutes: turns the Stop hook's feedback opened one after another with no
// turn's end between them, a compaction, then a turn that ended on a
// subagent still writing (background_tasks 1), while the runtime's own record
// still says idle since the first minute. The seat works all along, and its
// lead is told nothing. The control is the same seat with nothing left
// running: it is told once, idle from its turn's end and not from the
// record's stale time.
//
// What it costs when this fails: a lead is told a seat idled for an hour
// while it worked, and sends it work it is already doing.
func TestAWatchRoundTellsNoIdleOfASeatWorkingInTheBackground(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads and sets the environment
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	t0 := time.Date(2026, 3, 1, 6, 35, 0, 0, time.UTC)
	clock := func(hhmmss string) time.Time {
		v, err := time.Parse("15:04:05", hhmmss)
		if err != nil {
			t.Fatal(err)
		}
		return time.Date(t0.Year(), t0.Month(), t0.Day(), v.Hour(), v.Minute(), v.Second(), 0, time.UTC)
	}
	type hookEvent struct {
		at         time.Time
		kind       string
		background int
	}
	var events []hookEvent
	for _, at := range []string{"06:35:51", "06:36:12", "06:37:15", "06:40:52", "06:48:59", "06:49:53", "06:51:06",
		"06:59:39", "07:01:44", "07:02:11", "07:09:17", "07:13:02", "07:31:25"} {
		events = append(events, hookEvent{clock(at), contract.HookTurnStart, 0})
	}
	events = append(events, hookEvent{clock("06:39:41"), contract.HookTurnEnd, 1}, hookEvent{clock("07:09:47"), contract.HookSessionStart, 0})
	for _, m := range []string{"06:36", "06:37", "06:38", "06:39", "06:40", "06:41", "06:42", "06:43", "06:44", "06:48", "06:49",
		"06:50", "06:51", "06:52", "06:55", "06:59", "07:00", "07:01", "07:02", "07:03", "07:04", "07:05", "07:09", "07:10",
		"07:13", "07:14", "07:15", "07:16", "07:23", "07:24", "07:31", "07:34", "07:35", "07:44", "07:45", "07:46", "07:47",
		"07:48", "07:49", "07:50", "07:51"} {
		events = append(events, hookEvent{clock(m + ":30"), "tool.after", 0})
	}
	end := hookEvent{clock("07:46:45"), contract.HookTurnEnd, 1}
	recordSince := clock("06:41:00") // the runtime's record never moved from here

	// rowAt is the row skein-engine gives at v, as its last-hooks read does:
	// the last state's event, the last tool event and the last turn's start
	// or end, each by v.
	rowAt := func(events []hookEvent, v time.Time) spec.LastHook {
		h := spec.LastHook{Session: "s-builder-2", Agent: "builder-2"}
		for _, e := range events {
			switch {
			case e.at.After(v):
			case e.kind == "tool.after":
				if e.at.After(h.Tool) {
					h.Tool = e.at
				}
			case !e.at.Before(h.At):
				h.Kind, h.At = e.kind, e.at
			}
			if !e.at.After(v) && e.kind != "tool.after" && !e.at.Before(h.TurnAt) {
				h.Turn, h.TurnAt, h.Background = e.kind, e.at, e.background
			}
		}
		h.After = h.Tool.After(h.At)
		return h
	}

	replay := func(t *testing.T, events []hookEvent, from, to time.Time) []string {
		t.Helper()
		start := time.Now()
		file := idleLeadFleet(t, start, "busy", "")
		_ = os.MkdirAll(filepath.Join(filepath.Dir(file), "agents"), 0o700)
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), "agents", "builder-2.toml"), []byte("idle_notice_after = \"15m\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var told []string
		// every time moves by one shift, so the replay starts at start and the
		// rounds five minutes apart run ahead of the clock: the Engine's reading
		// is still asked at the clock's now, so BackgroundReach is the state
		// test's to hold, not this one's
		shift := start.Sub(from)
		for v := from; !v.After(to); v = v.Add(5 * time.Minute) {
			now := v.Add(shift)
			row := rowAt(events, v)
			for _, at := range []*time.Time{&row.At, &row.Tool, &row.TurnAt} {
				if !at.IsZero() {
					*at = at.Add(shift)
				}
			}
			dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "skein", "acme", "agents", "builder-2")
			rec := fmt.Sprintf(`{"pid":103,"cwd":%q,"sessionId":"s-builder-2","status":"idle","statusUpdatedAt":%d,"procStart":"p103"}`,
				dir, recordSince.Add(shift).UnixMilli())
			if err := os.WriteFile(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions", "103.json"), []byte(rec), 0o600); err != nil {
				t.Fatal(err)
			}
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: []spec.LastHook{row}} })
			if _, err := WatchRound(context.Background(), envDirs(t), file, &nfake.Fake{}, now); err != nil {
				t.Fatal(err)
			}
			notes, mark, _ := inbox.Held(envDirs(t), "acme", "shop-lead")
			_ = inbox.TakeTo(t.Context(), envDirs(t), "acme", "shop-lead", mark)
			for _, n := range notes {
				if strings.Contains(n.Text, "builder-2 idle") {
					told = append(told, v.Format("15:04")+" "+n.Text)
				}
			}
		}
		return told
	}

	if told := replay(t, append(events, end), clock("06:41:00"), clock("07:51:00")); len(told) != 0 {
		t.Errorf("a seat that worked all along was told idle: %q", told)
	}
	quiet := hookEvent{end.at, contract.HookTurnEnd, 0}
	var stopped []hookEvent
	for _, e := range events {
		if e.kind != "tool.after" || e.at.Before(quiet.at) {
			stopped = append(stopped, e)
		}
	}
	told := replay(t, append(stopped, quiet), clock("07:41:00"), clock("08:06:00"))
	if len(told) != 1 || !strings.HasPrefix(told[0], "08:06 ") || !strings.Contains(told[0], "builder-2 idle at its prompt for 19m") {
		t.Errorf("a seat idle since its turn ended at 07:46:45 is told once, at the round of 08:06, idle 19m: %q", told)
	}
}
