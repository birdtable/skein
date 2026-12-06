package read_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// A past snapshot shows each agent's state as at that moment,
// from its last hook event by then, by the live rule, and names the hook
// as its source: hub working, then waiting on a permission; shop-lead's
// session ended, so exited; builder-2, with no event, unknown, saying why.
// A moment before the first the index holds says so, once, and guesses no
// state.
//
// What it costs when this fails: scrolling the page back shows every
// agent unknown, or a state from after the moment asked about.
func TestAPastSnapshotIsEachAgentsHookEventsByThen(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	cfg.Hooks = pastIndex(t, filepath.Join(cfg.Dirs.State, "acme", "events"))
	r := read.New(cfg)
	at := func(ago time.Duration) (api.Snapshot, map[string]api.Agent) {
		t.Helper()
		s, err := r.Snapshot(bg, "acme", readtest.Now.Add(-ago))
		if err != nil {
			t.Fatal(err)
		}
		return s, agents(t, s)
	}
	source := func(a api.Agent) string {
		if a.StateSource == nil {
			return ""
		}
		return string(*a.StateSource)
	}
	s, as := at(150 * time.Minute)
	if hub := as["hub"]; s.Live || hub.State != "working" || source(hub) != "hook" || !slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("two and a half hours ago: hub %s from %q, sources %v", hub.State, source(hub), s.Sources)
	}
	_, as = at(time.Hour)
	if hub := as["hub"]; hub.State != "waiting on you" || source(hub) != "hook" || !slices.Contains(hub.Annotate, "permission prompt") {
		t.Errorf("an hour ago, hub: %+v", hub)
	}
	if lead := as["shop-lead"]; lead.State != "exited" || source(lead) != "hook" {
		t.Errorf("an hour ago, shop-lead: %s from %q", lead.State, source(lead))
	}
	if b := as["builder-2"]; b.State != "unknown" || source(b) != "" || !strings.Contains(b.Why, "no hook event of it") {
		t.Errorf("an hour ago, builder-2: %s from %q: %s", b.State, source(b), b.Why)
	}
	s, as = at(8 * 24 * time.Hour)
	said := 0
	for _, u := range s.Unread {
		if u.What == "the hook events" && strings.Contains(u.Why, "the first moment the index holds the hook events of") {
			said++
		}
	}
	if hub := as["hub"]; said != 1 || hub.State != "unknown" || source(hub) != "" || slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("eight days ago: hub %s from %q, said %d times, sources %v", hub.State, source(hub), said, s.Sources)
	}
}

// pastIndex is an index fed acme's spool in dir: hub began a turn three
// hours before the fixtures' moment and asked for a permission two hours
// before; shop-lead's session ended in between.
func pastIndex(t *testing.T, dir string) observe.HookIndex {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for i, e := range []struct {
		agent, session, kind, why string
		ago                       time.Duration
	}{
		{"hub", "11111111-1111-4111-8111-111111111111", spool.TurnStart, "", 3 * time.Hour},
		{"shop-lead", "22222222-2222-4222-8222-222222222222", spool.SessionEnd, "", 150 * time.Minute},
		{"hub", "11111111-1111-4111-8111-111111111111", spool.Attention, "permission", 2 * time.Hour},
	} {
		ev := spool.Event{V: spool.Version, ID: string(rune('a' + i)), TS: readtest.Now.Add(-e.ago), Project: "acme",
			Agent: e.agent, Session: e.session, Kind: e.kind, Src: "hook"}
		if e.why != "" {
			ev.Data = map[string]any{"why": e.why}
		}
		b, err := spool.Encode(ev)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, b...), '\n')
	}
	if err := os.WriteFile(spool.Day(dir, readtest.Now), lines, 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := index.Open(bg, t.TempDir(), index.Options{Now: func() time.Time { return readtest.Now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	if err := spool.Feed(bg, x.Feeder(), dir, readtest.Now.Add(-index.EventsKeep)); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Feeder().Flush(bg, index.Budget{}); err != nil {
		t.Fatal(err)
	}
	return observe.HookIndex{Held: x.Feeder(), Latest: read.HookLatest(x.Read()), LatestAt: read.HookLatestAt(x.Read())}
}
