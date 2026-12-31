package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// pageText is p's lines, a line each.
func pageText(p *tui.MacPage) string {
	if p == nil {
		return ""
	}
	out := make([]string, 0, len(p.Lines))
	for _, l := range p.Lines {
		out = append(out, l.Text)
		if l.Page != nil {
			out = append(out, pageText(l.Page))
		}
	}
	return strings.Join(out, "\n")
}

// Job slots says in one line which queue is full, and its page who holds each
// slot, longest first, and who waits, in turn; a slot whose file can't be read
// is held by somebody unread, never free (R5).
//
// What it costs when this fails: a person waits on a run and can't see whose
// it is, or that it has stalled.
func TestJobSlotsSaysWhoHoldsAndWho(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	tests := jobs.Queue{Name: "tests", Rule: roster.Job{Slots: 3}, Status: jobs.Status{
		Holders: []jobs.Holder{
			{Slot: 0, Project: "shop", Agent: "api-lead", Command: "task check", Since: ago(3), Unconfined: "signals_outside"},
			{Slot: 1, Project: "acme", Agent: "builder-1", Command: "go test ./...", Since: ago(72), Progress: ago(60)},
			{Slot: 2, Command: spec.SlotUnread, Since: ago(1)},
		},
		Waiting: []jobs.Holder{{Slot: -1, Project: "acme", Agent: "builder-2", Command: "task check", Since: ago(2)}, {Slot: -1, PID: 4120, Command: "make", Since: ago(1)}},
	}}
	build := jobs.Queue{Name: "build", Rule: roster.Job{Slots: 2}, Status: jobs.Status{Free: 2}}
	if got, want := slotsWords([]jobs.Queue{tests, build}, now), "tests: 2 waiting · build free"; got != want {
		t.Errorf("the row says %q, want %q", got, want)
	}
	if got, want := slotsWords([]jobs.Queue{build}, now), "all free"; got != want {
		t.Errorf("the row says %q, want %q", got, want)
	}
	p := slotsPage([]jobs.Queue{tests, build}, now)
	at := 0
	for _, want := range []string{"tests   3 of 3 in use", "acme/builder-1   1 h 12 min, no progress for 1 h", "shop/api-lead   3 min (signals not confined)   task check", "held, by whom is unread", "acme/builder-2   waits 2 min, next", "pid 4120, not an agent   waits 1 min   make", "build   2 of 2 free"} {
		i := strings.Index(pageText(p), want)
		if i < at {
			t.Fatalf("%q is missing or out of order in:\n%s", want, pageText(p))
		}
		at = i
	}
	if want := "3 of 5 in use, 2 waiting"; p.Edge != want {
		t.Errorf("the edge says %q, want %q", p.Edge, want)
	}
}

// Permissions counts who runs without prompts and lists every mode an agent
// has, the most open first; a fleet nobody read is named, never counted as
// none (R5).
//
// What it costs when this fails: a person takes "no agent" for true while a
// fleet's agents run unasked.
func TestPermissionsSaysWhoIsNeverAsked(t *testing.T) {
	t.Parallel()
	r := permissionsRow([]modeFleet{
		{name: "acme", agents: map[string][]string{"bypassPermissions": {"hub", "builder-1"}, "acceptEdits": {"web-lead"}}},
		{name: "shop", unread: "skein.toml line 3 doesn't read"},
	})
	if want := "acme's 2 agents skip Claude's prompts (bypass) · shop is unread"; r.Text != want {
		t.Errorf("the row says %q, want %q", r.Text, want)
	}
	text := pageText(r.Page)
	if never, edits := strings.Index(text, "acme   hub, builder-1"), strings.Index(text, "acme   web-lead"); never < 0 || edits < never || strings.Contains(text, "Asks first") || !strings.Contains(text, "shop   unread: skein.toml line 3") {
		t.Errorf("the page is\n%s", text)
	}
	if r = permissionsRow(nil); r.Text != "no agent skips Claude's prompts" {
		t.Errorf("with none the row says %q", r.Text)
	}
}

// The policy floor's page says who puts it in place on this machine, and
// never that it is in place, which nothing reads.
//
// What it costs when this fails: a person takes the floor for standing, or is
// told to write a file where skein knows no place for one.
func TestThePolicyFloorSaysWhoPlacesIt(t *testing.T) {
	t.Parallel()
	const path = "/etc/claude-code/managed-settings.json"
	for _, c := range []struct {
		f         *DoctorFloor
		bypass    int
		row, page string
		lacks     string
	}{
		{&DoctorFloor{Path: path}, 4, "not installed · optional, needs an admin", "A person with admin rights saves it at " + path, "is turned off"},
		{&DoctorFloor{Path: path, Writes: true}, 0, "not installed · skein fleet init writes it", "skein fleet init writes it at " + path, "To let skein write it"},
		{&DoctorFloor{}, 0, "none: skein knows no place for it on this system", "so it writes none", "To put it in place"},
		{nil, 0, "none: no fleet's agents take one", "", "To put it in place"},
	} {
		r := floorRow(c.f, c.bypass, fs.ErrNotExist)
		if text := pageText(r.Page); r.Text != c.row || !strings.Contains(text, c.page) || strings.Contains(text, c.lacks) {
			t.Errorf("the row says %q, want %q, and its page\n%s", r.Text, c.row, text)
		}
	}
}

// The accounts' row is the one in use and how much of its week is used, unread
// and never 0 where nobody read it (R5), then how many others are nearly out;
// only one in use that is nearly used takes the attention colour.
//
// What it costs when this fails: starts are queued on a full account nobody saw
// coming, or a person switches to one that is as full.
func TestTheAccountsRowSaysWhatIsUsedAndWhatIsLeft(t *testing.T) {
	t.Parallel()
	pct := func(f float64) *float64 { return &f }
	work := func(session, week *float64) account.Account {
		return account.Account{Name: "work", Active: true, SessionPct: session, WeekPct: week}
	}
	for _, c := range []struct {
		all  []account.Account
		want string
		attn bool
	}{
		{[]account.Account{work(pct(4), pct(10)), {WeekPct: pct(97)}, {SessionPct: pct(92)}, {WeekPct: pct(90)}}, "work in use, 10% of its week; 3 others nearly out", false},
		{[]account.Account{work(pct(93), pct(71)), {WeekPct: pct(5)}}, "work in use, 71% of its week and 93% of its session; 1 other", true},
		{[]account.Account{work(nil, nil), {}, {}}, "work in use, its week unread; 2 others unread", false},
		{[]account.Account{work(nil, pct(90))}, "work in use, 90% of its week", true},
	} {
		if r := accountsUsed(c.all); r.Text != c.want || r.Attn != c.attn {
			t.Errorf("the row says %q in the attention colour %v, not %q, %v", r.Text, r.Attn, c.want, c.attn)
		}
	}
}

// The sentence over the rows says skein has what it needs only where Claude
// Code's version was read, and never counts fleets nobody read as none (R5).
//
// What it costs when this fails: a computer with no Claude Code reads as ready.
func TestReadyIsSaidOnlyOfWhatWasRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		claude string
		fleets int
		want   string
	}{
		{"2.1.340", 4, "Ready for skein: claude 2.1.340, 4 fleets."},
		{"2.1.340", -1, "Ready for skein: claude 2.1.340, fleets unread."},
		{"", 1, "Claude Code's version is unread, so skein can't tell whether it is ready: 1 fleet."},
	} {
		if got := readyWords(c.claude, c.fleets); got != c.want {
			t.Errorf("it says %q, not %q", got, c.want)
		}
	}
}

// lookedEngine answers skein engine's reads, and nothing else.
type lookedEngine struct {
	run  spec.EngineOwnRun
	jobs spec.EngineJobs
	keep []spec.Keeping
}

func (l lookedEngine) OwnRun(context.Context) (spec.EngineOwnRun, error) { return l.run, nil }
func (l lookedEngine) Jobs(context.Context) (spec.EngineJobs, error)     { return l.jobs, nil }
func (l lookedEngine) Keeping(context.Context) ([]spec.Keeping, error)   { return l.keep, nil }

// The Engine's page says how it started, what keeps it up or when it stops by
// itself, when it was last down and that it does not start at login, which is
// how it comes; and its own jobs in plain words.
//
// What it costs when this fails: a person takes an Engine that rests for one
// that broke, or looks for its own work among the job slots.
func TestTheEnginesPageSaysWhatKeepsItUp(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 22, h, m, 0, 0, time.Local) }
	three := 3
	rests := at(14, 20)
	for _, c := range []struct {
		run  spec.EngineOwnRun
		want []string
	}{
		{spec.EngineOwnRun{StartedAt: at(12, 11), StartedBy: spec.EngineStartedByHand, NeededBy: "acme's hub runs", Gap: &spec.EngineGap{From: at(11, 45), To: at(12, 11)}},
			[]string{"started by a command.", "The Engine stays up because acme's hub runs.", "Events waiting   none · last down 26 min, 11:45 to 12:11", "Start at login   off · stops by itself once nothing needs it", "Restart          ", "Stop …           ", "Fleets …         acme", "acme         2 running · 1 off", "Busy with …      all idle", "writer       acme · none yet since the Engine started   3 waiting", "Saves changes, acme.", "compaction   failed at 11:00: no room. The data is as it was.", "Tidies its data."}},
		{spec.EngineOwnRun{StartedAt: at(9, 2), StartedBy: spec.EngineStartedByService, AtLogin: true, RestsAt: &rests},
			[]string{"started at login.", "Nothing needs the Engine: it stops by itself at 14:20.", "Start at login   on · it starts when you log in"}},
	} {
		got, err := engine.Look(t.Context(), lookedEngine{run: c.run, keep: []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}}, jobs: spec.EngineJobs{Jobs: []spec.JobState{{Name: "writer acme", Waiting: &three}, {Name: "compaction", Failed: at(11, 0).UTC().Format(time.RFC3339) + ": no room"}}}}, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		got.AtLogin = &c.run.AtLogin
		got.Count(func(string) (contract.Count, error) { return contract.Count{Running: 2, Off: 1}, nil })
		text := pageText(enginePage(got, eventsWaiting{}, nil, now))
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("the page lacks %q:\n%s", w, text)
			}
		}
	}
}

// Data says how much the databases take together and how old the oldest of
// their newest backups is; a size or a backup nobody read is counted apart,
// and a database with none is said to have none.
//
// What it costs when this fails: one fleet's backup from an hour ago hides
// another's that was never made, or an unread size reads as 0.
func TestDataSaysItsSizeAndItsOldestBackup(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	sizes := []spec.DatabaseGrowth{{Database: "fleet-acme", Bytes: 1 << 30, At: ago(4)}, {Database: "machine", Bytes: 1 << 29, At: ago(2)}}
	taken := func(acme, machine spec.DatabaseBackup) backupsRead {
		return backupsRead{found: map[string]spec.DatabaseBackup{"fleet-acme": acme, "machine": machine}}
	}
	unreadSize := []spec.DatabaseGrowth{sizes[0], {Database: "machine", Unread: "it is locked"}}
	for name, c := range map[string]struct {
		sizes []spec.DatabaseGrowth
		b     backupsRead
		row   string
		page  []string
	}{
		"both":        {sizes, taken(spec.DatabaseBackup{Taken: ago(3)}, spec.DatabaseBackup{Taken: ago(9)}), "1.6 GB · backed up 9 h ago", []string{"acme            1.1 GB      backed up 3 hours ago", "this computer   537 MB      backed up 9 hours ago", "Measured today."}},
		"one never":   {sizes, taken(spec.DatabaseBackup{Taken: ago(3)}, spec.DatabaseBackup{}), "1.6 GB · backed up 3 h ago · 1 never backed up", []string{"537 MB      never backed up"}},
		"never":       {sizes, taken(spec.DatabaseBackup{}, spec.DatabaseBackup{}), "1.6 GB · never backed up", nil},
		"one unread":  {sizes, taken(spec.DatabaseBackup{Taken: ago(3)}, spec.DatabaseBackup{Error: "no such folder"}), "1.6 GB · backed up 3 h ago · 1 backup unread", []string{"its backup is unread: no such folder"}},
		"none set":    {sizes, backupsRead{none: true}, "1.6 GB · no backup is set", []string{"under [backup] in machine.toml"}},
		"all unread":  {sizes, backupsRead{unread: "no answer"}, "1.6 GB · backups unread: no answer", []string{"The backups are unread: no answer"}},
		"size unread": {unreadSize, backupsRead{none: true}, "1.1 GB and 1 database unread · no backup is set", []string{"this computer   size unread: it is locked"}},
		"no size":     {nil, backupsRead{none: true}, "not measured yet", nil},
	} {
		r := dataRowOf(c.sizes, c.b, now)
		if r.Text != c.row {
			t.Errorf("%s: the row says %q, not %q", name, r.Text, c.row)
		}
		if len(c.sizes) == 0 {
			continue
		}
		for _, w := range c.page {
			if text := pageText(r.Page); !strings.Contains(text, w) {
				t.Errorf("%s: the page lacks %q:\n%s", name, w, text)
			}
		}
	}
}

// Only a Data row unread for want of an Engine or of skein-database is one that a start of it
// reads, and it names the one that is down: any other error is said and offers no start.
//
// What it costs when this fails: ↵ on Data opens nothing with the Engine down,
// or starts an Engine that already runs.
func TestDataIsStartedForOnlyWhereTheEngineIsDown(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineSizes
	was := EngineSizes
	t.Cleanup(func() { EngineSizes = was })
	for _, c := range []struct {
		err    error
		starts bool
		says   string
	}{
		{fmt.Errorf("sizes: %w", spec.ErrEngineDown), true, "the Engine isn't running"},
		{fmt.Errorf("sizes: %w", spec.ErrDatabaseDown), true, "skein-database isn't running"},
		{errors.New("its database is locked"), false, "its database is locked"},
	} {
		EngineSizes = func(string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
			return func(context.Context, time.Time) ([]spec.DatabaseSize, error) { return nil, c.err }
		}
		s := &appSource{d: paths.Dirs{State: isolate.TempDir(t)}}
		if r := s.dataRow(t.Context(), time.Now()); r.Unread != c.says || r.Starts != c.starts {
			t.Errorf("%v: %+v, want it unread as %q and started for %v", c.err, r, c.says, c.starts)
		}
	}
}
