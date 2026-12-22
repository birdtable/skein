package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	lead   = Agent{Name: "lead", Kind: "lead", Parent: "hub", State: contract.Idle} //nolint:gochecknoglobals // a fixed agent the tests read
	parked = []Member{{Name: "builder-2", Standing: "parked"}, {Name: "builder-3"}}
)

// #554: a lead idle at its prompt past its roster's threshold, with a member
// of its team parked, is one finding, kind "idle with a team standing down",
// dated from the start of the spell, told to the agent it reports to and the
// operator. Its words are what skein reads: who stands down, and the notes
// held for the team. They do not say work is ready.
//
// What it costs when this fails: a lead sits idle over a parked team for the
// night and nobody who can act is told.
func TestALeadIdleOverAParkedTeamIsOneFinding(t *testing.T) {
	since := t0
	team := []Member{{Name: "builder-2", Standing: "parked"}, {Name: "builder-3", Standing: "idle", Held: 3}, {Name: "builder-4"}}
	got, unread := AssessLead(lead, since, team, t0.Add(48*time.Minute), 45*time.Minute)
	if len(got) != 1 || len(unread) != 0 {
		t.Fatalf("%+v, unread %v", got, unread)
	}
	f := got[0]
	if f.Agent != "lead" || f.Kind != IdleLead || !f.Since.Equal(since) || f.Lead != "hub" || !f.Operator {
		t.Errorf("finding %+v", f)
	}
	if want := "builder-2 parked, builder-3 idle; 3 notes held for builder-3"; f.Detail != want {
		t.Errorf("detail %q, want %q", f.Detail, want)
	}
	if line := f.Line(t0.Add(48 * time.Minute)); line != "lead idle with a team standing down for 48m: "+f.Detail || strings.Contains(line, "ready") {
		t.Errorf("line %q", line)
	}
}

// The controls: nothing is said when the roster has not opted in, when the
// lead works or has not idled long enough, when the team runs, for the top
// agent and for an engineer with no team.
//
// What it costs when this fails: a hub is told about a lead that is busy,
// or every quiet night fills with notices.
func TestALeadIsNotToldOfWhenThereIsNothingToTell(t *testing.T) {
	at := t0.Add(48 * time.Minute)
	working := lead
	working.State = contract.Working
	top := lead
	top.Parent = "operator"
	for name, c := range map[string]struct {
		lead  Agent
		since time.Time
		team  []Member
		after time.Duration
	}{
		"the roster has not opted in": {lead, t0, parked, 0},
		"not idle long enough":        {lead, t0.Add(10 * time.Minute), parked, 45 * time.Minute},
		"the lead works":              {working, t0, parked, 45 * time.Minute},
		"the team runs":               {lead, t0, []Member{{Name: "builder-2"}, {Name: "builder-3"}}, 45 * time.Minute},
		"the top agent":               {top, t0, parked, 45 * time.Minute},
		"an engineer, no team":        {lead, t0, nil, 45 * time.Minute},
		"no parent named":             {Agent{Name: "lead", State: contract.Idle}, t0, parked, 45 * time.Minute},
	} {
		if got, unread := AssessLead(c.lead, c.since, c.team, at, c.after); len(got) != 0 || len(unread) != 0 {
			t.Errorf("%s: %+v, unread %v", name, got, unread)
		}
	}
}

// What cannot be read is said as unread, never as nothing: a lead whose idle
// time has no date cannot have a spell, and a team member whose inbox cannot
// be counted is named, with the finding still told on what is read.
//
// What it costs when this fails: "nothing is waiting" is said of an inbox
// nobody read (R5).
func TestWhatCannotBeReadIsSaidAsUnread(t *testing.T) {
	at := t0.Add(48 * time.Minute)
	got, unread := AssessLead(lead, time.Time{}, parked, at, 45*time.Minute)
	if len(got) != 0 || len(unread) != 1 || !strings.Contains(unread[0], "lead's idle time") {
		t.Errorf("an undated idle: %+v, unread %v", got, unread)
	}
	team := []Member{{Name: "builder-2", Standing: "parked"}, {Name: "builder-3", HeldUnread: true}}
	got, unread = AssessLead(lead, t0, team, at, 45*time.Minute)
	if len(got) != 1 || got[0].Detail != "builder-2 parked" || len(unread) != 1 || !strings.Contains(unread[0], "builder-3's inbox") {
		t.Errorf("an unread inbox: %+v, unread %v", got, unread)
	}
	got, unread = AssessLead(lead, t0, []Member{{Name: "builder-3", HeldUnread: true}}, at, 45*time.Minute)
	if len(got) != 0 || len(unread) != 1 {
		t.Errorf("only an unread inbox: %+v, unread %v", got, unread)
	}
}

// The finding reaches the agent the lead reports to and the fake notifier,
// once over three rounds; the lead taking a turn ends the spell, and the
// next idle is a new one, told again.
//
// What it costs when this fails: a hub is told every round, or never again
// after the first night.
func TestTheFindingIsToldOncePerSpell(t *testing.T) {
	fake := &nfake.Fake{}
	posted := map[string][]string{}
	now := t0.Add(48 * time.Minute)
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now }, Notifier: fake,
		Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
			posted[to] = append(posted[to], n.Text)
			return nil
		}}
	round := func(since time.Time) {
		t.Helper()
		f, _ := AssessLead(lead, since, parked, now, 45*time.Minute)
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		round(t0)
	}
	if len(posted["hub"]) != 1 || len(fake.Sent) != 1 || len(posted) != 1 {
		t.Fatalf("%d posted to hub, %d pushed, %v", len(posted["hub"]), len(fake.Sent), posted)
	}
	if !strings.Contains(posted["hub"][0], "lead idle with a team standing down for 48m: builder-2 parked") {
		t.Errorf("the note: %q", posted["hub"][0])
	}
	now = now.Add(2 * time.Hour)
	round(t0.Add(time.Hour + 30*time.Minute)) // the lead took a turn, and idled again
	if len(posted["hub"]) != 2 || len(fake.Sent) != 2 {
		t.Errorf("a second spell: %d posted, %d pushed", len(posted["hub"]), len(fake.Sent))
	}
}

// A team whose standing is dated is told of once for its wait. The
// notice's own turn, and any other the lead takes, ends the lead's idle but
// not the team's wait, so its next idle over the same wait tells no one. A
// member that stands down again is a new wait, told again.
//
// What it costs when this fails: a lead is woken by one wait five times, each
// turn re-reading 150k to 300k of context for news it already had.
func TestALeadIsToldOfItsTeamsWaitOnceAcrossItsOwnTurns(t *testing.T) {
	t.Parallel()
	posted := 0
	now := t0.Add(48 * time.Minute)
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now }, Post: func(_ context.Context, _ paths.Dirs, _, _ string, _ spec.InboxNote) error { posted++; return nil }}
	team := []Member{{Name: "builder-2", Standing: "parked", Since: t0.Add(-time.Hour)}, {Name: "builder-3", Standing: "idle", Since: t0.Add(-30 * time.Minute)}}
	round := func(l Agent, since time.Time) {
		t.Helper()
		f, _ := AssessLead(l, since, team, now, 45*time.Minute)
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	busy := lead
	busy.State = contract.Working
	round(lead, t0)
	round(busy, t0) // the notice's turn: no finding this round
	now = now.Add(time.Hour)
	round(lead, t0.Add(time.Hour)) // idle again, over the same wait
	if posted != 1 {
		t.Fatalf("one wait told %d times", posted)
	}
	team[1].Since = now.Add(-50 * time.Minute) // builder-3 worked, and stood down again
	round(lead, t0.Add(time.Hour))
	if posted != 2 {
		t.Errorf("a new wait: told %d times in all", posted)
	}
}

var engineer = Agent{Name: "builder-2", Kind: "builder", Parent: "lead", State: contract.Idle, Inbox: new(int)} //nolint:gochecknoglobals // a fixed agent the tests read

// #347: an engineer idle at its prompt past its roster's threshold with no
// note pending or held is one finding, told to the agent it reports to alone
// and dated from the spell's start. Its words say what skein reads, that no
// note waits, and not that it holds no ticket.
//
// What it costs when this fails: a lead's engineer sits idle with nothing to
// do for the night, and an operator's cron polls for it instead.
func TestAnEngineerIdleWithNothingWaitingIsToldToItsLead(t *testing.T) {
	got, unread := AssessIdle(engineer, t0, t0.Add(48*time.Minute), 30*time.Minute)
	if len(got) != 1 || len(unread) != 0 {
		t.Fatalf("%+v, unread %v", got, unread)
	}
	f := got[0]
	if f.Agent != "builder-2" || f.Kind != IdleAgent || !f.Since.Equal(t0) || f.Lead != "lead" || f.Operator {
		t.Errorf("finding %+v", f)
	}
	if line := f.Line(t0.Add(48 * time.Minute)); line != "builder-2 idle at its prompt for 48m: no note waits in its inbox" || strings.Contains(line, "ticket") {
		t.Errorf("line %q", line)
	}
}

// The controls: nothing is said when the roster has not opted in, when the
// engineer works or has not idled long enough, when a note waits or is held
// for it, while it holds or waits for a job slot or its slots are unread,
// for the top agent, and for an agent with no parent named.
//
// What it costs when this fails: a lead is told about an engineer that is
// busy, or about one whose next job is already in its inbox or its slot.
func TestAnEngineerIsNotToldOfWhenSomethingIsToldOrWaiting(t *testing.T) {
	at := t0.Add(48 * time.Minute)
	pending, held, working, top, job, jobsUnread := engineer, engineer, engineer, engineer, engineer, engineer
	pending.Inbox = new(int)
	*pending.Inbox = 1
	held.Held = 2
	working.State = contract.Working
	top.Parent = "operator"
	job.Jobs = 1                 // A heavy run held or queued under skein job
	jobsUnread.JobsUnread = true // said once by the caller, never read as none
	for name, c := range map[string]struct {
		a     Agent
		since time.Time
		after time.Duration
	}{
		"the roster has not opted in": {engineer, t0, 0},
		"not idle long enough":        {engineer, t0.Add(30 * time.Minute), 30 * time.Minute},
		"it works":                    {working, t0, 30 * time.Minute},
		"a note is pending":           {pending, t0, 30 * time.Minute},
		"a note is held":              {held, t0, 30 * time.Minute},
		"it holds a job slot":         {job, t0, 30 * time.Minute},
		"its job slots are unread":    {jobsUnread, t0, 30 * time.Minute},
		"the top agent":               {top, t0, 30 * time.Minute},
		"no parent named":             {Agent{Name: "x", State: contract.Idle, Inbox: new(int)}, t0, 30 * time.Minute},
	} {
		if got, unread := AssessIdle(c.a, c.since, at, c.after); len(got) != 0 || len(unread) != 0 {
			t.Errorf("%s: %+v, unread %v", name, got, unread)
		}
	}
}

// What cannot be read is unread, and then no notice goes: an idle time with
// no date, and an inbox nobody could count, are said and not read as "nothing
// waits" (R5).
//
// What it costs when this fails: a lead is told an engineer has nothing to
// do on the strength of an inbox that was never read.
func TestAnEngineersUnreadIdleOrInboxTellsNoOne(t *testing.T) {
	at := t0.Add(48 * time.Minute)
	got, unread := AssessIdle(engineer, time.Time{}, at, 30*time.Minute)
	if len(got) != 0 || len(unread) != 1 || !strings.Contains(unread[0], "builder-2's idle time") {
		t.Errorf("an undated idle: %+v, unread %v", got, unread)
	}
	blind := engineer
	blind.Inbox = nil
	got, unread = AssessIdle(blind, t0, at, 30*time.Minute)
	if len(got) != 0 || len(unread) != 1 || !strings.Contains(unread[0], "builder-2's inbox") {
		t.Errorf("an unread inbox: %+v, unread %v", got, unread)
	}
}
