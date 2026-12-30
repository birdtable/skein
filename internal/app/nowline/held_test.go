package nowline_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldRuns is acme/hq's run folder with a folder of its own for held lines,
// and a writer that does not write during the test unless every says.
func heldRuns(t *testing.T, every time.Duration) nowline.Runs {
	t.Helper()
	return nowline.Runs{Repo: "acme/hq", Folder: "docs/runs", Retries: 2, Budget: time.Minute, Every: every,
		Kept:  runlog.Kept{Dir: isolate.TempDir(t)},
		Pause: func(context.Context, time.Duration) error { return nil }}
}

// Twenty NOW lines handed to a worker between two of its turns are one commit on the
// day's log, in the order they came, and none is written before the
// writer's turn; a team whose day log is in its own folder gets its lines
// there, in a commit of its own.
//
// What it costs when this fails: every NOW line is a commit of its own, 6
// to 8 of the forge's calls each, about 7,000 calls a day on a budget every
// fleet of the login shares; or the lines of a turn land out of order.
func TestTwentyNowLinesInsideAMinuteAreOneCommit(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := heldRuns(t, time.Hour)
	forge := &runlog.FakeForge{Files: map[string]string{"docs/runs/shop/2026-12-09.md": "NOW (hub): first\n"}}
	defer nowline.Writing(t.Context(), forge, r, t.Logf)()
	ctx := nowline.Holding(t.Context(), forge, r)
	var want strings.Builder
	for i := range 20 {
		who := fmt.Sprintf("builder-%d", i%4)
		l, commit, err := nowline.Send(ctx, forge, r, nowline.Ask{Who: who, Text: fmt.Sprintf("step %d", i), At: at.Add(time.Duration(i) * time.Second)})
		if err != nil || commit != "" || !strings.HasPrefix(l.Said(commit), "held for acme/hq") {
			t.Fatalf("line %d: %q, %v, said %q; want it held", i, commit, err, l.Said(commit))
		}
		fmt.Fprintf(&want, "NOW (%s): 03:07Z step %d\n", who, i)
	}
	if _, _, err := nowline.Send(ctx, forge, r, nowline.Ask{Team: "shop", Who: "lead", Text: "shop's", At: at}); err != nil {
		t.Fatal(err)
	}
	if forge.Puts != 0 {
		t.Fatalf("%d writes before the writer's turn, want none", forge.Puts)
	}
	n, err := nowline.Flush(t.Context(), forge, r)
	if err != nil || n != 21 {
		t.Fatalf("the writer wrote %d lines, %v; want 21", n, err)
	}
	if forge.Puts != 2 {
		t.Errorf("%d commits for the turn's lines in two files, want 2", forge.Puts)
	}
	if got := forge.Files["docs/runs/2026-12-09.md"]; got != want.String() {
		t.Errorf("the day's log reads\n%s\nwant\n%s", got, want.String())
	}
	if got := forge.Files["docs/runs/shop/2026-12-09.md"]; got != "NOW (hub): first\nNOW (lead): 03:07Z shop's\n" {
		t.Errorf("the team's log reads %q", got)
	}
	if left, _ := r.Kept.Waiting(); len(left) != 0 {
		t.Errorf("%d lines still held after they were written", len(left))
	}
}

// A file the forge fails on keeps its held lines, and the next write puts
// them on the log once, in order, though the failed write had landed.
//
// What it costs when this fails: a turn's NOW lines vanish with one bad
// answer from GitHub, or land twice.
func TestHeldLinesTheForgeFailsOnAreWrittenOnceByTheNextWrite(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := heldRuns(t, time.Hour)
	forge := &runlog.FakeForge{Flaky: 1, Landed: true}
	defer nowline.Writing(t.Context(), forge, r, t.Logf)()
	ctx := nowline.Holding(t.Context(), forge, r)
	for _, text := range []string{"one", "two"} {
		if _, _, err := nowline.Send(ctx, forge, r, nowline.Ask{Who: "hub", Text: text, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := nowline.Flush(t.Context(), forge, r); err == nil || n != 0 {
		t.Fatalf("a write that failed: %d written, %v; want none, and why", n, err)
	}
	if left, _ := r.Kept.Waiting(); len(left) != 2 {
		t.Fatalf("%d lines held after a failed write, want 2", len(left))
	}
	if n, err := nowline.Flush(t.Context(), forge, r); err != nil || n != 2 {
		t.Fatalf("the next write: %d, %v", n, err)
	}
	if got, want := forge.Files["docs/runs/2026-12-09.md"], "NOW (hub): 03:07Z one\nNOW (hub): 03:07Z two\n"; got != want {
		t.Errorf("the log reads %q, want %q", got, want)
	}
}

// putSignal is a run repo that says on put each write it took.
type putSignal struct {
	*runlog.FakeForge
	put chan struct{}
}

func (f putSignal) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	commit, err := f.FakeForge.PutRunLog(ctx, p)
	select {
	case f.put <- struct{}{}:
	default:
	}
	return commit, err
}

// A worker's writer writes what it holds on its own, within its period;
// with no writer running, a line is written at once, as before.
//
// What it costs when this fails: a held line waits until the next NOW line
// of the fleet, or forever on a quiet one; or a process with no
// writer holds a line nobody writes.
func TestAWorkersWriterWritesTheHeldLinesWithinItsPeriod(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	forge := putSignal{&runlog.FakeForge{}, make(chan struct{}, 1)}
	r := heldRuns(t, 0)
	if _, commit, err := nowline.Send(t.Context(), forge, r, nowline.Ask{Who: "hub", Text: "at once", At: at}); err != nil || commit == "" || forge.Puts != 1 {
		t.Fatalf("no writer: %q, %v after %d writes; want written at once", commit, err, forge.Puts)
	}
	<-forge.put
	r.Every = 20 * time.Millisecond
	defer nowline.Writing(t.Context(), forge, r, t.Logf)()
	ctx := nowline.Holding(t.Context(), forge, r)
	if _, commit, err := nowline.Send(ctx, forge, r, nowline.Ask{Who: "hub", Text: "held", At: at}); err != nil || commit != "" {
		t.Fatalf("a writer: %q, %v; want it held", commit, err)
	}
	select {
	case <-forge.put:
	case <-time.After(10 * time.Second):
		t.Fatal("the writer did not write the held line within 10s")
	}
	if got, want := forge.Text("docs/runs/2026-12-09.md"), "NOW (hub): 03:07Z at once\nNOW (hub): 03:07Z held\n"; got != want {
		t.Errorf("the log reads %q, want %q", got, want)
	}
}

// While the writer's writes fail, a line handed in is held and says it is
// not written; the lead is told once, after the lines have waited LeadAfter,
// of whose they are; a write that lands ends it.
//
// What it costs when this fails: log now says held for a log that has taken
// no line for hours, and nobody learns of it.
func TestAWriterThatFailsSaysSoAndTellsTheLeadOnce(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	forge := &runlog.FakeForge{Refuse: errors.New("gh could not write: HTTP 403")}
	r := heldRuns(t, 10*time.Millisecond)
	r.LeadAfter = 50 * time.Millisecond
	told := make(chan []string, 100)
	r.Stuck = func(_ context.Context, who []string, _ time.Time, why string) error {
		if !strings.Contains(why, "HTTP 403") {
			t.Errorf("told why %q", why)
		}
		told <- who
		return nil
	}
	ctx := nowline.Holding(t.Context(), forge, r)
	ask := nowline.Ask{Who: "builder", Text: "one", At: at}
	if _, _, err := nowline.Send(ctx, forge, r, ask); err != nil {
		t.Fatalf("before any write failed: %v", err)
	}
	said := make(chan struct{}, 1) // a write failed
	stop := nowline.Writing(t.Context(), forge, r, func(string, ...any) {
		select {
		case said <- struct{}{}:
		default:
		}
	})
	defer stop()
	select {
	case who := <-told:
		if !slices.Equal(who, []string{"builder"}) {
			t.Errorf("told of %v, want builder", who)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the lead was not told within 10s")
	}
	ask.Text = "two"
	if _, _, err := nowline.Send(ctx, forge, r, ask); !errors.Is(err, nowline.ErrStuck) || !strings.Contains(err.Error(), "HTTP 403") {
		t.Errorf("a line while the writes fail: %v, want it said held, with why", err)
	}
	for range 4 { // several writes more, each failing
		select {
		case <-said:
		case <-time.After(10 * time.Second):
			t.Fatal("the writer made no more writes")
		}
	}
	stop()
	if n := len(told); n != 0 {
		t.Errorf("the lead told %d times more in one spell", n)
	}
	forge.Refuse = nil
	defer nowline.Writing(t.Context(), forge, r, t.Logf)()
	// The mark is a file, taken away by the writer with nothing to wait on.
	look := time.NewTicker(10 * time.Millisecond)
	defer look.Stop()
	for end := time.After(10 * time.Second); ; {
		if _, _, failing := r.Kept.Failing(); !failing {
			break
		}
		select {
		case <-look.C:
		case <-end:
			t.Fatal("the writes landed and are still said to fail")
		}
	}
}

// fullTeam is a run repo whose team log of the day is past what the forge
// reads.
type fullTeam struct{ *runlog.FakeForge }

func (f fullTeam) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	if file == path.Join("docs", "runs", "shop", "2026-12-09.md") {
		return spec.RunLogFile{}, spec.ErrRunLogFull
	}
	return f.FakeForge.RunLog(ctx, repo, file, commit)
}

// A team whose day log is full goes on in a further file of its own folder.
//
// What it costs when this fails: the team's lines move to the fleet's log
// halfway through a day, and its lead does not see them.
func TestAFullTeamLogGoesOnInTheTeamsFolder(t *testing.T) {
	t.Parallel()
	forge := fullTeam{&runlog.FakeForge{}}
	l, _, err := nowline.Write(t.Context(), forge, heldRuns(t, 0),
		nowline.Ask{Team: "shop", Who: "lead", Text: "on", At: time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)})
	if want := "docs/runs/shop/2026-12-09_02.md"; err != nil || l.File != want || forge.Files[want] == "" {
		t.Errorf("wrote %q, %v; want %s", l.File, err, want)
	}
}

// A folder of held lines that can't be listed is not an empty one: the writes
// are failing, and with nowhere to mark since when, the lead is told.
//
// What it costs when this fails: the lines wait in a folder nobody can read,
// and nobody is told.
func TestAHeldFolderThatCantBeListedTellsTheLead(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, 10*time.Millisecond)
	// A name with a NUL is refused by every system, and is not a missing one.
	r.Kept.Dir += "\x00"
	told := make(chan struct{}, 1)
	r.Stuck = func(context.Context, []string, time.Time, string) error {
		select {
		case told <- struct{}{}:
		default:
		}
		return nil
	}
	defer nowline.Writing(t.Context(), &runlog.FakeForge{}, r, t.Logf)()
	select {
	case <-told:
	case <-time.After(10 * time.Second):
		t.Fatal("the lead was not told within 10s")
	}
}

// A line no worker took is kept with why, and the next writer puts it on
// the log once, in its team's file where the day's is there, whether a
// writer's turn or another line's write takes it. Held for LeadAfter it is
// overdue, for its writer to be told once and for status until it is
// written.
//
// What it costs when this fails: a line that said held never lands, or
// lands in two files, or its writer hears of it every minute (B-727).
func TestALineNoWorkerTookIsKeptAndWrittenByTheNextWriter(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := heldRuns(t, time.Hour)
	r = nowline.Keeping(r, state, "acme")
	const team, own = "docs/runs/shop/2026-12-09.md", "docs/runs/2026-12-09.md"
	for _, c := range []struct {
		name  string
		write func(f *runlog.FakeForge) error
		own   string
	}{
		{"a writer's turn", func(f *runlog.FakeForge) error { _, err := nowline.Flush(t.Context(), f, r); return err }, ""},
		{"another line's write", func(f *runlog.FakeForge) error {
			_, _, err := nowline.Write(t.Context(), f, r, nowline.Ask{Who: "hub", Text: "next", At: at})
			return err
		}, "NOW (hub): 03:07Z next\n"},
	} {
		if _, err := nowline.Hold(r, nowline.Ask{Team: "shop", Who: "lead", Text: "held one", At: at}, "no worker for acme"); err != nil {
			t.Fatal(err)
		}
		untold := nowline.Untold(state)
		if got, err := untold.Overdue(time.Now()); err != nil || len(got) != 0 {
			t.Fatalf("%s: a line just held is overdue: %+v, %v", c.name, got, err)
		}
		later := time.Now().Add(nowline.LeadAfter + time.Second)
		got, err := untold.Overdue(later)
		if err != nil || len(got) != 1 || got[0].Who != "lead" || got[0].Project != "acme" || got[0].Why != "no worker for acme" {
			t.Fatalf("%s: overdue %+v, %v; want lead's line and why", c.name, got, err)
		}
		if err := untold.Told(got[0]); err != nil {
			t.Fatal(err)
		}
		if again, _ := untold.Overdue(later); len(again) != 0 {
			t.Errorf("%s: told, and still to tell: %+v", c.name, again)
		}
		all, _ := nowline.Overdue(state, "acme", later)
		if said := nowline.OverdueSaid(all); !strings.Contains(said, "1 run-log line is held") || !strings.Contains(said, "no worker for acme") {
			t.Errorf("%s: status says %q", c.name, said)
		}
		f := &runlog.FakeForge{Files: map[string]string{team: "NOW (lead): first\n"}}
		if err := c.write(f); err != nil {
			t.Fatal(err)
		}
		if f.Files[team] != "NOW (lead): first\nNOW (lead): 03:07Z held one\n" || f.Files[own] != c.own {
			t.Errorf("%s: the team's log %q, the day's own %q", c.name, f.Files[team], f.Files[own])
		}
		if left, _ := os.ReadDir(r.Kept.Dir); len(left) != 0 {
			t.Errorf("%s: %d files left once it was written, the told mark among them", c.name, len(left))
		}
	}
}
