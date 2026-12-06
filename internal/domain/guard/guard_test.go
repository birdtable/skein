package guard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
)

func f64(v float64) *float64 { return &v }

var (
	read  = time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	reset = time.Date(2026, 10, 21, 15, 40, 0, 0, time.UTC)
)

// report is cswap's reading: account 2 (work) active, at pct of its 5-hour
// window, and account 3 with a profile of its own at 10%.
func report(pct float64) accounts.Report {
	week := read.Add(72 * time.Hour)
	at := read
	return accounts.Report{Active: 2, SwitchPct: f64(90), Accounts: []accounts.Account{
		{Number: 2, Name: "work", Active: true, SessionPct: f64(pct), WeekPct: f64(40), SessionReset: &reset, WeekReset: &week, ReadAt: &at},
		{Number: 3, Name: "kim@example.com", SessionPct: f64(10), WeekPct: f64(10), SessionReset: &reset, WeekReset: &week, ReadAt: &at},
	}}
}

// spent is report with account 3 also at pct of its 5-hour window, its
// reset half an hour after account 2's: every account over the reserve.
func spent(pct float64) accounts.Report {
	r := report(pct)
	later := reset.Add(30 * time.Minute)
	r.Accounts[1].SessionPct, r.Accounts[1].SessionReset = f64(pct), &later
	return r
}

// testHomes are the homes the account guard's tests run over.
func testHomes() []accounts.Home {
	return []accounts.Home{{Label: "default", Switched: true}, {Label: "account-3", Account: 3}, {Label: "work-home"}, {Label: "spare", Err: errors.New("no such folder")}}
}

// pick is s with the account its pin names chosen, as the planner does once
// per start (accounts.Match).
func pick(s contract.Start) contract.Start {
	s.Acct, s.PickErr = accounts.Match(s.Account, testHomes(), accounts.Report{})
	return s
}

func guardAt(src accounts.Source, now time.Time) *Account {
	return &Account{On: true, Now: func() time.Time { return now },
		Accounts: &accounts.Port{Src: src, Homes: testHomes}}
}

// The guard: every account at 99% with the first reset at 15:40Z queues the
// start with that reason, and at 15:41 by a fake clock it starts. A pin
// reads its own account, never the active one. A reading that does not
// parse, or one older than 30 minutes, refuses with the reading named, and
// so does a home that will not read. [guards] account = false passes, and
// says so.
//
// What it costs when this fails: a crashed agent restarts straight into a
// spent account and sits there for hours, holding memory and a slot.
func TestTheAccountGuardQueuesASpentAccount(t *testing.T) {
	ctx := context.Background()
	src := &accounts.Fake{Report: spent(99)}
	v := guardAt(src, read.Add(5*time.Minute)).Check(ctx, pick(contract.Start{Agent: "builder-2"}))
	if !v.Refused || v.Unread || v.Until == nil || !v.Until.Equal(reset) || !strings.HasPrefix(v.Reason, "limit, until 15:40Z today (5-hour window resets)") || v.Code() != ending.Code(ending.Refused) {
		t.Fatalf("every account at 99%%: %+v", v)
	}
	src.Report.Accounts[0].ReadAt = ptr(reset.Add(time.Minute))
	if v := guardAt(src, reset.Add(time.Minute)).Check(ctx, pick(contract.Start{Agent: "builder-2"})); v.Refused {
		t.Errorf("at 15:41: %+v", v)
	}
	src.Report = report(99)
	if v := guardAt(src, read.Add(5*time.Minute)).Check(ctx, pick(contract.Start{Agent: "builder-2", Account: "account-3"})); v.Refused {
		t.Errorf("a pinned profile read the active account: %+v", v)
	}
	if v := guardAt(src, read.Add(5*time.Minute)).Check(ctx, pick(contract.Start{Agent: "builder-2", Account: "work-home"})); v.Refused {
		t.Errorf("a home cswap does not manage was refused: %+v", v)
	}
	for name, tc := range map[string]struct {
		src   accounts.Source
		at    time.Time
		start contract.Start
		why   string
	}{
		"stale":       {&accounts.Fake{Report: report(10)}, read.Add(31 * time.Minute), contract.Start{}, "more than 30m"},
		"switcher":    {&accounts.Fake{Err: errors.New("sequence.json: unexpected end of JSON input")}, read, contract.Start{}, "could not be read"},
		"no reading":  {&accounts.Fake{Report: func() accounts.Report { r := report(10); r.Accounts[0].ReadAt = nil; return r }()}, read, contract.Start{}, "has not read"},
		"one window":  {&accounts.Fake{Report: func() accounts.Report { r := report(10); r.Accounts[0].WeekPct = nil; return r }()}, read, contract.Start{}, "window"},
		"no active":   {&accounts.Fake{Report: func() accounts.Report { r := report(10); r.Active = 0; return r }()}, read, contract.Start{}, "no active account"},
		"no reset":    {&accounts.Fake{Report: func() accounts.Report { r := spent(99); r.Accounts[0].SessionReset = nil; return r }()}, read, contract.Start{}, "reset was not read"},
		"bad home":    {&accounts.Fake{Report: report(10)}, read, contract.Start{Account: "spare"}, "could not be read"},
		"no such pin": {&accounts.Fake{Report: report(10)}, read, contract.Start{Account: "nobody"}, "which account"},
	} {
		v := guardAt(tc.src, tc.at).Check(ctx, pick(tc.start))
		if !v.Refused || !v.Unread || !strings.Contains(v.Reason, tc.why) || v.Code() != ending.Code(ending.Failed) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	g := guardAt(&accounts.Fake{Report: report(99)}, read)
	g.On = false
	if v := g.Check(ctx, pick(contract.Start{})); v.Refused || !v.Off {
		t.Errorf("turned off: %+v", v)
	}
	if v := guardAt(&accounts.Fake{Err: accounts.ErrNoSwitcher}, read).Check(ctx, pick(contract.Start{})); v.Refused {
		t.Errorf("no switcher: %+v", v)
	}
}

// An account read with no five-hour window (a plan with none) starts on its
// weekly window alone: it passes with room and says there is no five-hour
// window, is held at the reserve by the weekly share, and with neither window
// it still refuses as unread.
//
// What it costs when this fails: every start on such an account queues for
// good, or one runs past a full week.
func TestAnAccountWithNoFiveHourWindowIsGuardedByItsWeek(t *testing.T) {
	ctx := context.Background()
	noSession := func(week float64) accounts.Report {
		r := report(0)
		r.Accounts[0].SessionPct, r.Accounts[0].SessionReset, r.Accounts[0].NoSession = nil, nil, true
		r.Accounts[0].WeekPct = f64(week)
		return r
	}
	v := guardAt(&accounts.Fake{Report: noSession(10)}, read).Check(ctx, pick(contract.Start{Agent: "builder-2"}))
	if v.Refused || !strings.Contains(v.Reason, "has room (no five-hour window)") {
		t.Errorf("room: %+v", v)
	}
	r := noSession(96)
	r.Accounts[1].SessionPct, r.Accounts[1].WeekPct = f64(96), f64(96)
	v = guardAt(&accounts.Fake{Report: r}, read).Check(ctx, pick(contract.Start{Agent: "builder-2"}))
	if !v.Refused || v.Unread || !strings.Contains(v.Reason, "7-day") || v.Until == nil {
		t.Errorf("weekly past the reserve: %+v", v)
	}
	r = noSession(10)
	r.Accounts[0].WeekPct, r.Accounts[0].NoSession = nil, false
	v = guardAt(&accounts.Fake{Report: r}, read).Check(ctx, pick(contract.Start{Agent: "builder-2"}))
	if !v.Refused || !v.Unread {
		t.Errorf("neither window: %+v", v)
	}
}

func ptr[T any](v T) *T { return &v }

// threeAccounts is cswap's reading on 27 Oct 2026 at noon UTC, made-up accounts
// acme-main (active), acme-2 and acme-3, each at its week share and all with
// the same reset but the first's, which is at 13:59 on 1 Nov.
func threeAccounts(main, two, three float64) accounts.Report {
	at := time.Date(2026, 10, 27, 11, 50, 0, 0, time.UTC)
	r1 := time.Date(2026, 11, 1, 13, 59, 0, 0, time.UTC)
	r2 := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	s := time.Date(2026, 10, 27, 17, 0, 0, 0, time.UTC)
	acct := func(n int, name string, wk float64, reset time.Time) accounts.Account {
		return accounts.Account{Number: n, Name: name, Active: n == 1, SessionPct: f64(20), WeekPct: f64(wk), SessionReset: &s, WeekReset: &reset, ReadAt: &at}
	}
	return accounts.Report{Active: 1, SwitchPct: f64(90), Accounts: []accounts.Account{
		acct(1, "acme-main", main, r1), acct(2, "acme-2", two, r2), acct(3, "acme-3", three, r2)}}
}

func noon(src accounts.Source) *Account {
	g := guardAt(src, time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC))
	g.Accounts = &accounts.Port{Src: src, Homes: func() []accounts.Home {
		return []accounts.Home{{Label: "default", Switched: true}, {Label: "account-3", Account: 3}}
	}}
	return g
}

// cswap's 90% line decides when to
// move to another account, and a start stops only when every account is at
// or above the reserve (95 unless machine.toml says), the last few percent
// being kept for general questions. While one has room, the start goes
// ahead and cswap moves it there.
//
// What it costs when this fails: three accounts at 90% and over refuse
// every start for five days, with the last tenth of each week unused.
func TestAStartIsHeldOnlyWhenEveryAccountIsAtTheReserve(t *testing.T) {
	ctx := context.Background()
	// two cases, read in full
	v := noon(&accounts.Fake{Report: threeAccounts(90, 92, 94)}).Check(ctx, pick(contract.Start{Agent: "reviewer"}))
	if v.Refused || !strings.Contains(v.Reason, "acme-main has room") {
		t.Errorf("90, 92 and 94 with a reserve of 95: %+v", v)
	}
	v = noon(&accounts.Fake{Report: threeAccounts(99, 93, 97)}).Check(ctx, pick(contract.Start{Agent: "reviewer"}))
	if v.Refused || !strings.Contains(v.Reason, "acme-2 has the most room, at 93%") {
		t.Errorf("the active account full, two with room: %+v", v)
	}
	// every account at or above the reserve: held, to the earliest reset,
	// which is acme-main's, with its date and its window
	full := noon(&accounts.Fake{Report: threeAccounts(95, 96, 100)})
	want := time.Date(2026, 11, 1, 13, 59, 0, 0, time.UTC)
	v = full.Check(ctx, pick(contract.Start{Agent: "reviewer"}))
	if !v.Refused || v.Unread || v.Until == nil || !v.Until.Equal(want) || v.Code() != ending.Code(ending.Refused) ||
		!strings.HasPrefix(v.Reason, "limit, until Sun 1 Nov 13:59Z (7-day window resets): acme-main is at 95% of its 7-day limit") ||
		!strings.Contains(v.Reason, "every account is at or above account_reserve, 95%") {
		t.Errorf("all three at 95 and over: %+v", v)
	}
	// the exact line is full: 94.9 is not
	if v := noon(&accounts.Fake{Report: threeAccounts(94.9, 99, 100)}).Check(ctx, pick(contract.Start{})); v.Refused {
		t.Errorf("94.9 under 95: %+v", v)
	}
	// the earliest reset is the first account to have room again, not the active one's
	if v := noon(&accounts.Fake{Report: threeAccounts(99, 99, 99)}).Check(ctx, pick(contract.Start{})); v.Until == nil || !v.Until.Equal(want) {
		t.Errorf("earliest of three: %+v", v)
	}
	r := threeAccounts(99, 99, 99)
	early := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	r.Accounts[2].WeekReset = &early
	if v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{})); !v.Refused || !v.Until.Equal(early) || !strings.Contains(v.Reason, "until Fri 30 Oct 08:00Z (7-day window resets): acme-3 ") {
		t.Errorf("acme-3 resets first: %+v", v)
	}
	// machine.toml's reserve moves the line
	low := noon(&accounts.Fake{Report: threeAccounts(97, 97, 97)})
	low.Reserve = f64(96)
	if v := low.Check(ctx, pick(contract.Start{})); !v.Refused || !strings.Contains(v.Reason, "account_reserve, 96%") {
		t.Errorf("97s under a reserve of 96: %+v", v)
	}
	// a pin has nowhere to be moved to: its own account, full, holds it
	if v := noon(&accounts.Fake{Report: threeAccounts(10, 10, 99)}).Check(ctx, pick(contract.Start{Account: "account-3"})); !v.Refused || v.Until == nil ||
		!strings.Contains(v.Reason, "account_reserve is 95%") {
		t.Errorf("a pin on a full account: %+v", v)
	}
	// a reading not taken on an account that could have room refuses and names it
	r = threeAccounts(99, 99, 10)
	r.Accounts[2].ReadAt = nil
	if v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{})); !v.Refused || !v.Unread || !strings.Contains(v.Reason, "acme-3") {
		t.Errorf("an account unread: %+v", v)
	}
	r = threeAccounts(99, 99, 99)
	old := time.Date(2026, 10, 27, 11, 0, 0, 0, time.UTC)
	r.Accounts[1].ReadAt = &old
	if v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{})); !v.Refused || !v.Unread || !strings.Contains(v.Reason, "acme-2's usage was read 1h0m0s ago") {
		t.Errorf("an account stale: %+v", v)
	}
}

// A reset says its date unless it is today, and its window.
//
// What it costs when this fails: "until 13:59Z" reads as this afternoon for
// a reset five days away, and a hub asks why the time does not match.
func TestALimitsHoldNamesTheWindowAndTheDate(t *testing.T) {
	ctx := context.Background()
	r := threeAccounts(99, 99, 99)
	soon := time.Date(2026, 10, 27, 14, 40, 0, 0, time.UTC)
	r.Accounts[0].SessionPct, r.Accounts[0].SessionReset = f64(99), &soon
	// the active account's two windows are both full: free when the later resets
	if v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{})); !strings.Contains(v.Reason, "until Sun 1 Nov 13:59Z (7-day window resets)") {
		t.Errorf("both windows over, the later: %+v", v)
	}
	r = threeAccounts(10, 10, 10)
	for i := range r.Accounts {
		r.Accounts[i].SessionPct, r.Accounts[i].SessionReset = f64(99), &soon
	}
	v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{}))
	if !v.Refused || !strings.HasPrefix(v.Reason, "limit, until 14:40Z today (5-hour window resets): ") {
		t.Errorf("a 5-hour reset this afternoon: %+v", v)
	}
	// a plan's line carries no room line: parking frees no account
	if strings.Contains(v.Reason, "idle") {
		t.Errorf("%+v", v)
	}
}

// The guard through cswap's own files: a cache that does not parse is
// unread, and refuses with the file named.
//
// What it costs when this fails: a usage table cswap left half-written reads
// as an empty one and a start goes onto a spent account, or the refusal
// names no account and the person cannot tell which file to look at.
func TestABrokenCacheRefusesWithTheFileNamed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "sequence.json"), []byte(`{"activeAccountNumber":1,"accounts":{"1":{"email":"a@example.com"}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(`{"schemaVersion": 2, "accounts": {`), 0o600)
	v := guardAt(accounts.Cswap{Dir: dir}, read).Check(context.Background(), pick(contract.Start{}))
	if !v.Refused || !v.Unread || !strings.Contains(v.Reason, "account-1") {
		t.Errorf("%+v", v)
	}
}

// Check asks every guard in order, names each, and returns the first
// refusal with all the verdicts, so a plan says everything at once.
//
// What it costs when this fails: a plan stops at the first refusal and the
// person fixes one guard only to meet the next, or an unread guard's refusal
// leaves with the code of a held one.
func TestEveryGuardIsAskedInOrder(t *testing.T) {
	ok, no, no2 := &Fake{ID: "cap"}, &Fake{ID: "memory", Verdict: contract.Verdict{Refused: true, Reason: "pressure"}}, &Fake{ID: "phase", Verdict: contract.Verdict{Refused: true, Unread: true}}
	var r Registry
	r.MustAdd("cap", ok).MustAdd("memory", no).MustAdd("phase", no2)
	first, all := Check(context.Background(), &r, contract.Start{Agent: "b"})
	if first == nil || first.Guard != "memory" || len(all) != 3 || len(no2.Called) != 1 || all[0].Code() != 0 || all[2].Code() != ending.Code(ending.Failed) {
		t.Errorf("%+v %+v", first, all)
	}
	if (&Fake{}).Name() != "fake" || (&Account{}).Name() != "account" {
		t.Error("names")
	}
}

// Of the accounts with room, the one with the most is named, the
// 60% one over the 80% one, whichever order cswap lists them.
//
// What it costs when this fails: the start is said to go to the fuller
// account, and a person reading the plan looks in the wrong place.
func TestTheAccountWithTheMostRoomIsNamed(t *testing.T) {
	ctx := context.Background()
	for _, r := range []accounts.Report{threeAccounts(99, 80, 60), threeAccounts(99, 60, 80)} {
		v := noon(&accounts.Fake{Report: r}).Check(ctx, pick(contract.Start{}))
		if v.Refused || !strings.Contains(v.Reason, "acme-3 has the most room, at 60%") && !strings.Contains(v.Reason, "acme-2 has the most room, at 60%") ||
			strings.Contains(v.Reason, "at 80%") {
			t.Errorf("80%% and 60%%: %+v", v)
		}
	}
}

// A reset is "today" by UTC whatever zone the clock is in, so a
// plan read in two zones says the same day and the same time.
//
// What it costs when this fails: a machine east of Greenwich says "until
// 18:00 today" where another says the day after, for one reset.
func TestAResetIsTodayByUTCWhateverTheClocksZone(t *testing.T) {
	ctx := context.Background()
	east := time.FixedZone("east", 13*3600) // 12:00 UTC on 27 Oct is 01:00 on the 28th here
	g := func(r accounts.Report) *Account {
		a := noon(&accounts.Fake{Report: r})
		a.Now = func() time.Time { return time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC).In(east) }
		return a
	}
	r := threeAccounts(99, 99, 99)
	for i := range r.Accounts {
		at := time.Date(2026, 10, 27, 18, 0, 0, 0, time.UTC) // 07:00 on the 28th here, today in UTC
		r.Accounts[i].WeekReset = &at
	}
	if v := g(r).Check(ctx, pick(contract.Start{})); !strings.HasPrefix(v.Reason, "limit, until 18:00Z today (7-day window resets)") {
		t.Errorf("a reset later today in UTC: %+v", v)
	}
	for i := range r.Accounts {
		at := time.Date(2026, 10, 28, 5, 0, 0, 0, time.UTC) // 18:00 on the 28th here, tomorrow in UTC
		r.Accounts[i].WeekReset = &at
	}
	if v := g(r).Check(ctx, pick(contract.Start{})); !strings.HasPrefix(v.Reason, "limit, until Wed 28 Oct 05:00Z (7-day window resets)") {
		t.Errorf("a reset after UTC midnight: %+v", v)
	}
}

// --past-limit lets a full account through, says it did, and lifts
// nothing else. A reading not taken still refuses, and a start the flag
// would not have changed says it lifted nothing.
//
// What it costs when this fails: a critical fix waits hours for a reset
// with the flag given, or the flag starts an agent on an account whose
// usage nobody could read.
func TestPastLimitLiftsOnlyAFullAccount(t *testing.T) {
	ctx := context.Background()
	s := pick(contract.Start{Agent: "builder-2", PastLimit: true})
	v := guardAt(&accounts.Fake{Report: spent(99)}, read.Add(5*time.Minute)).Check(ctx, s)
	if v.Refused || !v.PastLimit || v.Until != nil || v.Reason != "work is at 99% of its 5-hour limit; past it by --past-limit" {
		t.Errorf("full account with the flag: %+v", v)
	}
	// without the flag the same reading holds
	if v := guardAt(&accounts.Fake{Report: spent(99)}, read.Add(5*time.Minute)).Check(ctx, pick(contract.Start{Agent: "builder-2"})); !v.Refused || v.PastLimit {
		t.Errorf("full account without it: %+v", v)
	}
	// a usage reading too old to trust is still unread
	v = guardAt(&accounts.Fake{Report: spent(99)}, read.Add(2*time.Hour)).Check(ctx, s)
	if !v.Refused || !v.Unread || v.PastLimit || v.Code() != ending.Code(ending.Failed) {
		t.Errorf("unread with the flag: %+v", v)
	}
	// the switched home with another account free: it lifted nothing
	v = noon(&accounts.Fake{Report: threeAccounts(99, 80, 60)}).Check(ctx, s)
	if v.Refused || v.PastLimit || !strings.HasPrefix(v.Reason, "--past-limit lifted nothing: acme-main is at 99%") {
		t.Errorf("room elsewhere with the flag: %+v", v)
	}
	// the guard off: nothing to lift
	g := noon(&accounts.Fake{Report: threeAccounts(99, 99, 99)})
	g.On = false
	if v := g.Check(ctx, s); v.Refused || !strings.HasPrefix(v.Reason, "--past-limit lifted nothing: turned off") {
		t.Errorf("guard off with the flag: %+v", v)
	}
}
