package read_test

import (
	"context"
	"errors"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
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
