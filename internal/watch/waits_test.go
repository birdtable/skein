package watch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// An agent that waits on a CI run is told once when it ends, whatever it is
// the head of: a run by its id, even one made and ended before the wait was
// asked, which a read of the runs made since the ask misses, so the read
// reaches back to the oldest wait's own run; and the first run on a tag or a
// branch made since the ask. A run still going, another ref's run and a run
// of another repo tell no one, and a second round tells nothing again. The
// record is removed once told.
//
// What it costs when this fails: a builder waiting on a release run that
// ended while it registered the wait sleeps on it until the idle alarm, or
// is told of the same run every round.
func TestAWaitedRunsEndIsToldOnceEvenWhenItEndedBeforeTheWait(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	made := asked.Add(-3 * time.Hour)
	run := func(id, branch string, created time.Time, status string) spec.CIRun {
		r := spec.CIRun{ID: id, Name: "release", SHA: "9f3c2a1b7e5d40c8", Status: status, Branch: branch, Created: created, URL: "https://ci.example.com/" + id}
		if status == "completed" {
			r.Conclusion, r.Ended = "success", created.Add(20*time.Minute)
		}
		return r
	}
	forge := &standinForge{runs: []spec.CIRun{
		run("77", "main", made, "completed"),
		run("78", "v0.3.0", asked.Add(time.Minute), "completed"),
		run("79", "v0.3.1", asked.Add(time.Minute), "completed"),
		run("80", "v0.4.0", asked.Add(time.Minute), "in_progress"),
		run("81", "v0.3.0", asked.Add(2*time.Minute), "completed"),
		run("5", "main", made.Add(-time.Hour), "completed"),
	}}
	ws := []spec.Wait{
		{Agent: "builder", Repo: "acme/shop", Run: "77", Since: asked, Until: asked.Add(4 * time.Hour), Created: made},
		{Agent: "builder-2", Repo: "acme/shop", Ref: "v0.3.0", Since: asked, Until: asked.Add(4 * time.Hour)},
		{Agent: "builder-2", Repo: "acme/shop", Ref: "v0.4.0", Since: asked, Until: asked.Add(4 * time.Hour)},
		{Agent: "builder-2", Repo: "acme/shop", Ref: "v0.5.0", Since: asked, Until: asked.Add(4 * time.Hour)},
	}
	type note struct{ to, text string }
	var posted []note
	now := asked.Add(10 * time.Minute)
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Waits: &contract.Kept{}, Now: func() time.Time { return now },
		Post: func(_ paths.Dirs, _, to string, n spec.InboxNote) error {
			posted = append(posted, note{to, n.Text})
			return nil
		}}
	for _, w := range ws {
		if err := d.Waits.PutWait(context.Background(), "acme", w); err != nil {
			t.Fatal(err)
		}
	}
	round := func() []string {
		t.Helper()
		found, unread := Waits(context.Background(), forge, ws, now)
		if _, err := Round(context.Background(), "acme", found, d); err != nil {
			t.Fatal(err)
		}
		return unread
	}

	if unread := round(); len(unread) != 0 {
		t.Fatalf("unread: %v", unread)
	}
	if len(forge.sinces) != 1 || !forge.sinces[0].Equal(made) {
		t.Errorf("the runs were read since %v, want one read, reaching back to the oldest wait's run made at %v", forge.sinces, made)
	}
	if len(posted) != 2 {
		t.Fatalf("told %+v, want the run by id and the tag's first run", posted)
	}
	for _, want := range []note{
		{"builder", "builder CI: acme/shop run 77 success at 9f3c2a1b7 · https://ci.example.com/77"},
		{"builder-2", "builder-2 CI: acme/shop run 78 success at 9f3c2a1b7 · https://ci.example.com/78"},
	} {
		if i := slices.IndexFunc(posted, func(n note) bool { return n.to == want.to }); i < 0 || !strings.HasPrefix(posted[i].text, want.text) {
			t.Errorf("no note %q to %s in %+v", want.text, want.to, posted)
		}
	}
	if left, err := d.Waits.Waits(context.Background(), "acme"); err != nil || len(left) != 2 || left[0].Ref != "v0.4.0" || left[1].Ref != "v0.5.0" {
		t.Errorf("the record holds %+v %v, want the two waits not told", left, err)
	}

	// the record keeps what was not told, and a round on it tells nothing again
	ws, posted = ws[2:], nil
	now = now.Add(time.Minute)
	round()
	if len(posted) != 0 {
		t.Errorf("waits on a run going and on a tag with no run told %+v", posted)
	}
	ws = []spec.Wait{{Agent: "builder", Repo: "acme/shop", Run: "77", Since: asked, Until: asked.Add(4 * time.Hour), Created: made}}
	round()
	if len(posted) != 0 {
		t.Errorf("a second round told the same run again: %+v", posted)
	}
}

// A repo whose runs could not be read is said, and its waits are told
// nothing and stay until their Until, which tells them as unseen once; a
// read cut short is the same as one that failed; and a repo with waits costs
// one read for all of them, a repo with none no read.
//
// What it costs when this fails: a forge that is down reads as a run that
// never ended, or a wait is dropped unseen, or the forge's shared budget is
// spent a wait.
func TestAnUnreadableForgeTellsNoWaitAndKeepsItUntilItsUntil(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	forge := &standinForge{runErr: errors.New("gh answered for acme/shop's CI runs with 100 of 340 runs")}
	ws := []spec.Wait{
		{Agent: "builder", Repo: "acme/shop", Run: "77", Since: asked, Until: asked.Add(time.Hour), Created: asked.Add(-time.Hour)},
		{Agent: "builder-2", Repo: "acme/shop", Ref: "v0.3.0", Since: asked, Until: asked.Add(2 * time.Hour)},
	}
	found, unread := Waits(context.Background(), forge, ws, asked.Add(30*time.Minute))
	if len(found) != 0 || len(unread) != 1 || !strings.Contains(unread[0], "acme/shop: gh answered") || len(forge.sinces) != 1 {
		t.Fatalf("found %+v, unread %v, %d reads", found, unread, len(forge.sinces))
	}
	found, unread = Waits(context.Background(), forge, ws, asked.Add(70*time.Minute))
	if len(unread) != 1 || len(found) != 1 || found[0].Kind != CIWaitUnseen || found[0].Agent != "builder" || !found[0].Wait.Same(ws[0]) {
		t.Fatalf("past its until, found %+v, unread %v", found, unread)
	}
	if line := found[0].Line(asked); !strings.Contains(line, "run 77 not seen to end by 04:00Z") {
		t.Errorf("the unseen wait reads %q", line)
	}
	if found, unread := Waits(context.Background(), forge, nil, asked); len(found) != 0 || len(unread) != 0 || len(forge.sinces) != 2 {
		t.Errorf("no wait: found %+v, unread %v, %d reads", found, unread, len(forge.sinces))
	}
}

// A wait whose note could not be posted stays, and is posted again next
// round; one told is removed, and a record that could not be changed is said.
//
// What it costs when this fails: a note lost to a full disk is never sent
// again, or a record that is never emptied is read every round for good.
func TestAWaitWhoseNoteFailedStays(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	w := spec.Wait{Agent: "builder", Repo: "acme/shop", Run: "77", Since: at, Until: at.Add(time.Hour)}
	f := waitFinding(w, spec.CIRun{ID: "77", SHA: "abc", Status: "completed", Conclusion: "failure", Ended: at.Add(time.Minute)})
	fail, now := true, at
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Waits: &contract.Kept{}, Now: func() time.Time { return now },
		Post: func(paths.Dirs, string, string, spec.InboxNote) error {
			if fail {
				return errors.New("disk full")
			}
			return nil
		}}
	if err := d.Waits.PutWait(context.Background(), "acme", w); err != nil {
		t.Fatal(err)
	}
	if _, err := Round(context.Background(), "acme", []Finding{f}, d); err != nil {
		t.Fatal(err)
	}
	if left, _ := d.Waits.Waits(context.Background(), "acme"); len(left) != 1 {
		t.Fatalf("a wait whose note failed left the record: %+v", left)
	}
	// A failed note waits out its back-off before the next try.
	fail, now = false, at.Add(time.Minute)
	sent, err := Round(context.Background(), "acme", []Finding{f}, d)
	if err != nil || len(sent) != 1 || sent[0].Err != "" {
		t.Fatalf("the second round sent %+v %v", sent, err)
	}
	if left, _ := d.Waits.Waits(context.Background(), "acme"); len(left) != 0 {
		t.Errorf("a wait told stayed: %+v", left)
	}
}

// A waited run's marks are kept for CIWindow from its end and no longer: a
// round that reads no forge, or cannot, never tells it again, and an older
// mark is dropped.
//
// What it costs when this fails: a waiter is told of its run's end twice, or
// the ledger keeps every run's mark for good.
func TestAWaitedRunsMarkIsKeptForTheWindow(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	key := Finding{Agent: "builder-2", Kind: CIWaited, Since: ended, Run: "acme/shop/101"}.Key() + "|builder-2"
	if !ciKept(key, ended.Add(CIWindow-time.Second)) || ciKept(key, ended.Add(CIWindow)) {
		t.Errorf("%s is kept outside the window or dropped inside it", key)
	}
	if ciKept(Finding{Agent: "builder-2", Kind: Question, Since: ended}.Key()+"|x", ended) {
		t.Error("a question's mark is kept as a CI run's")
	}
}
