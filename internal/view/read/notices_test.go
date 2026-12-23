package read_test

import (
	"context"
	"errors"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// While the notices to the operator fail, a live snapshot's Needs you has
// one item of kind notices, its headline and words spec's, since the first
// failure, and the home lists it; with the rows unread there is no item and
// the snapshot's unread says why; with every notice delivered there is
// neither (V-9, V-11).
//
// What it costs when this fails: notices to the person stop reaching them
// and the page, the one place left to tell them, says nothing.
func TestTheViewSaysTheNoticesToYouAreNotGettingThrough(t *testing.T) { //nolint:paralleltest // readtest.Config sets the environment
	since := readtest.Now.Add(-30 * time.Minute)
	failing := &spec.NoticesFailing{Count: 3, Since: since, Tried: readtest.Now.Add(-5 * time.Minute),
		Next: readtest.Now.Add(4 * time.Minute), Err: "the ntfy channel answered 502 Bad Gateway"}
	snap := func(f *spec.NoticesFailing, err error) api.Snapshot {
		t.Helper()
		cfg := readtest.Config(t)
		cfg.Notices = func(context.Context, string) (*spec.NoticesFailing, error) { return f, err }
		s, serr := read.New(cfg).Snapshot(bg, "acme", time.Time{})
		if serr != nil {
			t.Fatal(serr)
		}
		return s
	}
	kinds := func(s api.Snapshot) (n []api.NeedsYou) {
		for _, x := range s.NeedsYou {
			if x.Kind == "notices" {
				n = append(n, x)
			}
		}
		return n
	}
	whys := func(s api.Snapshot) (w []string) {
		for _, u := range s.Unread {
			if u.What == "notices to you" {
				w = append(w, u.Why)
			}
		}
		return w
	}

	s := snap(failing, nil)
	got := kinds(s)
	want := "3 since " + since.In(time.Local).Format("15:04") + ". The last try, at " +
		failing.Tried.In(time.Local).Format("15:04") + ": the ntfy channel answered 502 Bad Gateway."
	if len(got) != 1 || got[0].Headline != "Notices to you are not getting through" || got[0].Title != "Your notices" || got[0].What != want ||
		got[0].Agent != "" || got[0].Since == nil || !got[0].Since.Equal(since) {
		t.Fatalf("failing: the notices items are %+v; want one, %q", got, want)
	}

	s = snap(nil, errors.New("skein-engine did not answer: refused"))
	if len(kinds(s)) != 0 || len(whys(s)) != 1 || whys(s)[0] != "skein-engine did not answer: refused" {
		t.Errorf("unread: items %+v, unread %q; want no item and the reason once", kinds(s), whys(s))
	}

	s = snap(nil, nil)
	if len(kinds(s)) != 0 || len(whys(s)) != 0 {
		t.Errorf("delivered: items %+v, unread %q; want neither", kinds(s), whys(s))
	}
}

// A project's count of what needs a person is the count line's,
// contract.Tally over its agents, whatever its list holds beside them: here
// the notices item, which is no agent's, and a stalled slot of the agent that
// waits on an answer too.
//
// What it costs when this fails: the app says 3 need you of a fleet that
// skein agent says 1 of.
func TestAProjectsCountIsTheCountLines(t *testing.T) { //nolint:paralleltest // readtest.Config sets the environment
	cfg := readtest.Config(t)
	cfg.Notices = func(_ context.Context, project string) (*spec.NoticesFailing, error) {
		if project != "acme" {
			return nil, nil //nolint:nilnil // none fail, as the reader says it
		}
		return &spec.NoticesFailing{Count: 3, Since: readtest.Now.Add(-30 * time.Minute)}, nil
	}
	held := spec.SlotHolder{Project: "acme", Agent: "shop-lead", Progress: readtest.Now.Add(-42 * time.Minute)}
	cfg.Stalled = func(time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string) {
		return []spec.StalledSlot{{Holder: held, Queue: "heavy-test", Quiet: 42 * time.Minute}}, nil, ""
	}
	h, agents, err := read.New(cfg).HomeAndAgents(bg)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]int{}
	for _, n := range h.NeedsYou {
		listed[n.Project]++
	}
	if listed["acme"] != 3 {
		t.Fatalf("acme's list is %+v; want the question, the stalled slot and the notices", h.NeedsYou)
	}
	for _, p := range h.Projects {
		var seen []contract.Seen
		for _, a := range agents[p.Name] {
			s := contract.Seen{State: contract.State(a.State), Stalled: p.Name == held.Project && a.Name == held.Agent}
			if len(a.Annotate) > 0 {
				s.WaitingFor = a.Annotate[0]
			}
			seen = append(seen, s)
		}
		want := contract.Tally(seen, false)
		if p.NeedsYou != want.NeedsYou || p.Running != want.Running || p.Failed != want.Down {
			t.Errorf("%s counts %d need you, %d running, %d down; the count line's are %+v", p.Name, p.NeedsYou, p.Running, p.Failed, want)
		}
		if p.Name == "acme" && p.NeedsYou != 1 {
			t.Errorf("acme counts %d need you, want shop-lead alone", p.NeedsYou)
		}
	}
}
