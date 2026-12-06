package superset

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// emptyList makes the fake's workspaces list answer [] while on is true, as
// a Superset host that is restarting does.
func emptyList(t *testing.T, on bool) {
	t.Helper()
	if on {
		t.Setenv("SKEIN_FAKE_SUPERSET_EMPTY", "1")
		return
	}
	if err := os.Unsetenv("SKEIN_FAKE_SUPERSET_EMPTY"); err != nil {
		t.Fatal(err)
	}
}

// One listing that does not hold a recorded workspace is no proof it
// is gone. Retire, and an orphan's archive, read the list as [] once: the
// record is kept and marked unseen, and nothing is archived; a later run
// that finds the workspace again archives it and forgets the record.
//
// What it costs when this fails: a listing glitch forgets the record while
// the workspace stays, tagged, and since skein no longer counts it as its
// own, nothing archives it again: a sidebar row a person clears by hand.
func TestOneEmptyListingKeepsTheRecordAndALaterRunArchives(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	records := t.TempDir()
	first := &Launcher{Run: Exec, Records: records}
	for _, a := range []string{"builder-2", "old"} {
		h, err := first.Start(ctx, "acme", a, cmdFor(a))
		if err != nil {
			t.Fatal(err)
		}
		if err := first.Close(ctx, h, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := first.readRecord("acme", "builder-2")
	o, _ := first.readRecord("acme", "old")
	gone := spec.Orphan{Launcher: "superset", Agent: "old", Key: o.Workspace, Name: "acme-old"}

	emptyList(t, true)
	if err := first.Retire(ctx, "acme", spec.NewHandle("superset", "builder-2", b.Workspace, supersetState{}), spec.Settled{Agent: "builder-2", Dirty: count(0), Unpushed: count(0), StoodDown: true}); err != nil {
		t.Fatal(err)
	}
	if err := first.ArchiveOrphan(ctx, "acme", gone); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"builder-2", "old"} {
		rec, err := first.readRecord("acme", a)
		if err != nil || rec.Unseen.IsZero() {
			t.Errorf("%s's record after one empty listing: %v %+v", a, err, rec)
		}
	}
	if strings.Contains(calledSuperset(t, dir), "workspaces archive") {
		t.Fatal("an empty listing archived")
	}

	emptyList(t, false)
	later := &Launcher{Run: Exec, Records: records}
	if err := later.Retire(ctx, "acme", spec.NewHandle("superset", "builder-2", b.Workspace, supersetState{}), spec.Settled{Agent: "builder-2", Dirty: count(0), Unpushed: count(0), StoodDown: true}); err != nil {
		t.Fatal(err)
	}
	if err := later.ArchiveOrphan(ctx, "acme", gone); err != nil {
		t.Fatal(err)
	}
	c := calledSuperset(t, dir)
	if !strings.Contains(c, "workspaces archive "+b.Workspace) || !strings.Contains(c, "workspaces archive "+o.Workspace) {
		t.Errorf("the later run's archives:\n%s", c)
	}
	if recs, _ := later.records("acme"); len(recs) != 0 {
		t.Errorf("records after the archives: %+v", recs)
	}
}

// A record is forgotten only when a later run's listing still does
// not hold its workspace; two empty listings in one run keep it.
//
// What it costs when this fails: a workspace that is truly gone keeps its
// record for good, or one run's two reads forget what a restart hid.
func TestTwoEmptyListingsInTwoRunsForgetTheRecord(t *testing.T) {
	fakeSuperset(t)
	ctx := context.Background()
	records := t.TempDir()
	first := &Launcher{Run: Exec, Records: records}
	h, err := first.Start(ctx, "acme", "old", cmdFor("old"))
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	gone := spec.Orphan{Launcher: "superset", Agent: "old", Key: h.Key, Name: "acme-old"}
	emptyList(t, true)
	for range 2 {
		if err := first.ArchiveOrphan(ctx, "acme", gone); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := first.readRecord("acme", "old"); err != nil {
		t.Fatalf("one run's two empty listings forgot the record: %v", err)
	}
	unseen, err := first.Unseen("acme")
	if err != nil || len(unseen) != 1 || unseen[0].Agent != "old" || unseen[0].Name != "acme-old" || unseen[0].Since.IsZero() {
		t.Errorf("unseen: %v %+v", err, unseen)
	}
	later := &Launcher{Run: Exec, Records: records}
	if err := later.ArchiveOrphan(ctx, "acme", gone); err != nil {
		t.Fatal(err)
	}
	if _, err := later.readRecord("acme", "old"); !os.IsNotExist(err) {
		t.Errorf("a later run's empty listing kept the record: %v", err)
	}
}
