package read_test

import (
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Each stalled slot is one Needs you item of kind stalled, named by its
// holder, since its run last used CPU time: on its project's snapshot and
// the home, and a pid's on the home alone, as this machine's. The words
// say how long, who waits, three by name, and that nothing was ended. A
// holder that was not read is no item, only the strip's, and slots not
// read at all are said unread (#396, V-9, V-11).
//
// What it costs when this fails: a hung heavy run holds the machine's slot
// for hours while the page shows every agent as fine, or the page calls a
// run it could not read stalled.
func TestTheViewSaysAStalledSlot(t *testing.T) { //nolint:paralleltest // readtest.Config sets the environment
	last := readtest.Now.Add(-42 * time.Minute)
	slots := []spec.StalledSlot{
		{Holder: spec.SlotHolder{Slot: 0, Project: "acme", Agent: "builder-2", Command: "go test ./...", Progress: last},
			Queue: "heavy-test", Quiet: 42 * time.Minute, Waiting: 5, Waiters: []string{"acme/hub", "tidy/builder", "pid 77", "acme/e2e", "acme/lead"}},
		{Holder: spec.SlotHolder{Slot: 1, PID: 4242, Command: "make verify"}, Queue: "check", Quiet: 65 * time.Minute},
	}
	unreadSlots := []spec.UnreadSlot{{Queue: "heavy-test", Slot: 1, Why: "its holder's note could not be read"}}
	cfg := readtest.Config(t)
	cfg.Stalled = func(time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string) { return slots, unreadSlots, "" }
	r := read.New(cfg)
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := stalledItems(s.NeedsYou)
	if len(got) != 1 {
		t.Fatalf("the snapshot's stalled items are %+v; want builder-2's alone", got)
	}
	want := api.NeedsYou{Project: "acme", Agent: "builder-2", Kind: "stalled", Since: &last,
		Headline: "builder-2's heavy-test run has stalled",
		What:     "No CPU time for 42m. hub, tidy/builder, pid 77 and 2 more wait behind it. Nothing was ended: it or its lead decides."}
	if g := got[0]; g.Project != want.Project || g.Agent != want.Agent || g.Headline != want.Headline || g.What != want.What || g.Since == nil || !g.Since.Equal(last) || g.Title != "" {
		t.Errorf("the item is %+v\nwant %+v", g, want)
	}

	h, err := r.Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	items := stalledItems(h.NeedsYou)
	if len(items) != 2 {
		t.Fatalf("the home's stalled items are %+v; want builder-2's and the pid's", items)
	}
	var pid api.NeedsYou
	for _, n := range items {
		if n.Agent == "" {
			pid = n
		}
	}
	if pid.Project != "" || pid.Title != "pid 4242" || pid.Headline != "pid 4242's check run has stalled" || pid.Since != nil ||
		pid.What != "No CPU time for 1h5m. Nothing waits behind it. Nothing was ended: it or its lead decides." {
		t.Errorf("the pid's item is %+v", pid)
	}
	if u := h.Machine.UnreadSlots; len(u) != 1 || u[0] != (api.UnreadSlot{Queue: "heavy-test", Slot: 1, Why: "its holder's note could not be read"}) {
		t.Errorf("the strip's unread slots are %+v", u)
	}

	cfg.Stalled = func(time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string) { return nil, nil, "permission denied" }
	h, err = read.New(cfg).Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, u := range h.Unread {
		if u.What == "the job slots" && u.Why == "permission denied" {
			said++
		}
	}
	if len(stalledItems(h.NeedsYou)) != 0 || said != 1 || h.Machine.UnreadSlots == nil || len(h.Machine.UnreadSlots) != 0 {
		t.Errorf("slots unread: items %+v, said %d times, strip %+v; want none, once, []", stalledItems(h.NeedsYou), said, h.Machine.UnreadSlots)
	}
}

func stalledItems(n []api.NeedsYou) (out []api.NeedsYou) {
	for _, x := range n {
		if x.Kind == "stalled" {
			out = append(out, x)
		}
	}
	return out
}
