package cswap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// fixtureHomes are the machine's homes over the fixture: the default home,
// whose login cswap rewrites (the active account, 2, work); a cswap run
// profile on account 1; one on account 3, whose usage row is another
// account's; a home cswap does not manage; and one that could not be read.
func fixtureHomes() []spec.ConfigHome {
	return []spec.ConfigHome{
		{Label: "default", Dir: "/h/.claude", Source: "default", Default: true, Switched: true},
		{Label: "alex", Dir: "/s/1-alex/config", Source: "cswap", Account: 1},
		{Label: "kim", Dir: "/s/3-kim/config", Source: "cswap", Account: 3},
		{Label: "plain", Dir: "/h/plain", Source: "machine"},
		{Label: "broken", Dir: "/h/broken", Source: "machine", Err: errors.New("permission denied")},
	}
}

// bindings is the binding's home for each session: s1 ran in the
// alex profile, s9 in a home the machine no longer has, s2 has none.
var bindings = map[string]string{"s1": "alex", "s9": "gone"}

func portOver(dir string) *Port {
	return &Port{Src: Cswap{Dir: dir}, Homes: fixtureHomes, HomeOf: func(s string) (string, error) { return bindings[s], nil }}
}

func reset(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

// Each home reads through the port as through the old reader
// (Reader): the switched default home is the active account's room, its
// five-hour window at 93% being nearer its limit than the week's 71%; the
// alex profile is account 1's week, 48% to 12%; the slot whose usage row
// is another account's, and the home that could not be read, are unread
// with the old reader's reason; the home cswap does not manage is none.
// Classes are a subscription for each home.
//
// What it costs when this fails: the guard moving to the port reads a
// different room than the one it reads today, or a home nobody read as
// one with no limit.
func TestThePortReadsAsTheReaderDid(t *testing.T) {
	p := portOver(fixture)
	old := Reader(Cswap{Dir: fixture}, fixtureHomes)
	want := map[string]spec.Quota{
		"default": {Used: 93, Limit: 100, ResetAt: reset("2026-10-21T14:10:00Z"), Confidence: FiveHour},
		"alex":    {Used: 48, Limit: 100, ResetAt: reset("2026-10-24T08:00:00Z"), Confidence: SevenDay},
		"plain":   {None: true},
	}
	for _, h := range fixtureHomes() {
		q, err := p.Reading(h.Label)
		r, oerr := old(context.Background(), spec.Account{Home: h.Label})
		switch w, ok := want[h.Label]; {
		case ok:
			// the nearer window; the windows themselves are held below
			near := spec.Quota{None: q.None, Used: q.Used, Limit: q.Limit, ResetAt: q.ResetAt, Confidence: q.Confidence}
			if err != nil || near != w {
				t.Errorf("%s: %+v, %v, want %+v", h.Label, q, err, w)
			}
		case !errors.Is(err, spec.ErrUnread) || q != (spec.Quota{}):
			t.Errorf("%s: %+v, %v, want unread", h.Label, q, err)
		}
		// The old reader's answer for the same home: its reason where it
		// had one, its windows where it read them, unmanaged where none.
		switch {
		case oerr != nil:
			if err == nil || !strings.Contains(err.Error(), oerr.Error()) {
				t.Errorf("%s: the old reader said %v, the port %v", h.Label, oerr, err)
			}
		case r.Unmanaged != "":
			if !q.None {
				t.Errorf("%s: unmanaged before, %+v now", h.Label, q)
			}
		case r.Use.Why != "":
			if err == nil || !strings.Contains(err.Error(), r.Use.Why) {
				t.Errorf("%s: the old reader said %q, the port %v", h.Label, r.Use.Why, err)
			}
		default:
			if s, w := r.Use.SessionPct, r.Use.WeekPct; w == nil || q.Used != max(*w, *s) {
				t.Errorf("%s: the old reader read %v and %v, the port %+v", h.Label, s, w, q)
			}
		}
	}
	if got := p.Classes(); !slices.Equal(got, []spec.Class{"subscription:default", "subscription:alex", "subscription:kim", "subscription:plain", "subscription:broken"}) {
		t.Errorf("Classes = %v", got)
	}
}

// A usage table that is missing is unread for every account, with the
// reason, never 0; no switcher folder at all is none, as the old reader's
// NoSwitcher was; a home the machine does not have is unread.
//
// What it costs when this fails: a start goes ahead on an account read as
// 0% used because its usage was never read.
func TestAMissingUsageTableIsUnreadNotZero(t *testing.T) {
	dir := copyTree(t)
	if err := os.Remove(filepath.Join(dir, usageFile)); err != nil {
		t.Fatal(err)
	}
	p := portOver(dir)
	for _, label := range []string{"default", "alex"} {
		q, err := p.Reading(label)
		if !errors.Is(err, spec.ErrUnread) || q != (spec.Quota{}) || !strings.Contains(err.Error(), "the usage table could not be read") {
			t.Errorf("%s with no usage.json: %+v, %v", label, q, err)
		}
	}
	if q, err := portOver(filepath.Join(dir, "nowhere")).Reading("default"); err != nil || !q.None {
		t.Errorf("no switcher: %+v, %v, want none", q, err)
	}
	if _, err := p.Reading("elsewhere"); !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), "not among the machine's homes") {
		t.Errorf("a home the machine does not have: %v", err)
	}
}

// A session's basis is the subscription of the home its binding
// names, so one in a cswap run profile names that profile; a binding that
// names no home, names one the machine does not have, or cannot be read
// is unread.
//
// What it costs when this fails: a session's cost is put on the active
// account when it ran on a profile's own.
func TestABasisComesFromTheBindingsHome(t *testing.T) {
	p := portOver(fixture)
	if b, err := p.Basis("s1"); err != nil || b != (spec.Basis{Class: "subscription:alex", Units: Units}) {
		t.Errorf("s1: %+v, %v", b, err)
	}
	for _, s := range []string{"s2", "s9"} {
		if b, err := p.Basis(s); !errors.Is(err, spec.ErrUnread) || b != (spec.Basis{}) {
			t.Errorf("%s: %+v, %v, want unread", s, b, err)
		}
	}
	p.HomeOf = func(string) (string, error) { return "", errors.New("binding.json: unexpected end of JSON input") }
	if _, err := p.Basis("s1"); !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), "binding could not be read") {
		t.Errorf("an unreadable binding: %v", err)
	}
	if _, err := (&Port{Src: Cswap{Dir: fixture}}).Basis("s1"); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("no binding reader: %v", err)
	}
}

// The Account suite holds the port over the fixture: the default home is
// readable, kim's slot unreadable, the unmanaged home none, and nothing it
// returns holds the planted credential file's text.
//
// What it costs when this fails: cswap answers the guard the way the suite
// forbids, a zero for unread or a credential in a reason.
func TestCswapKeepsTheAccountContract(t *testing.T) {
	contract.Account(t, func(*testing.T) contract.AccountCase {
		return contract.AccountCase{Accounts: portOver(fixture), Readable: "default", Unreadable: "kim", NoLimit: "plain",
			Session: "s1", Unknown: "s2", Secret: "a credential file, which the reader never opens", Unmanaged: "plain"}
	})
}

// useOf is a port reading as the old reader's AccountUse, for comparing
// the two: the windows it read, when, and its label.
func useOf(q spec.Quota) spec.AccountUse {
	u := spec.AccountUse{Label: q.Label, NoSession: q.NoSession}
	if q.Unread != "" {
		u.Why = q.Unread
		return u
	}
	if !q.ReadAt.IsZero() {
		u.ReadAt = &q.ReadAt
	}
	for _, w := range []struct {
		win   spec.Window
		pct   **float64
		reset **time.Time
	}{{q.FiveHour, &u.SessionPct, &u.SessionReset}, {q.SevenDay, &u.WeekPct, &u.WeekReset}} {
		if w.win.Read {
			*w.pct = &w.win.Pct
			if !w.win.Reset.IsZero() {
				*w.reset = &w.win.Reset
			}
		}
	}
	return u
}

// #2063: what the guard weighs comes through the port as the old reader
// handed it: each window of a home's account with its reset, when it was
// read, the accounts a switched home's start could move to, a pinned home
// with none, and the home cswap does not manage as ErrUnmanaged, never
// unread.
//
// What it costs when this fails: the account guard moved onto the port
// holds a start the old reader let go, or lets one go on a full account.
func TestThePortMovesAsTheReaderDid(t *testing.T) {
	t.Parallel()
	p := portOver(fixture)
	old := Reader(Cswap{Dir: fixture}, fixtureHomes)
	same := func(a, b spec.AccountUse) bool {
		f := func(x *float64) any {
			if x == nil {
				return nil
			}
			return *x
		}
		g := func(x *time.Time) any {
			if x == nil {
				return nil
			}
			return x.UTC()
		}
		return a.Label == b.Label && a.NoSession == b.NoSession && f(a.SessionPct) == f(b.SessionPct) && f(a.WeekPct) == f(b.WeekPct) &&
			g(a.SessionReset) == g(b.SessionReset) && g(a.WeekReset) == g(b.WeekReset) && g(a.ReadAt) == g(b.ReadAt)
	}
	moved := 0
	for _, h := range fixtureHomes() {
		r, oerr := old(context.Background(), spec.Account{Home: h.Label})
		others, switched, err := p.Movable(h.Label)
		switch {
		case oerr != nil:
			if !errors.Is(err, spec.ErrUnread) {
				t.Errorf("%s: the old reader said %v, Movable %v", h.Label, oerr, err)
			}
			continue
		case r.Unmanaged != "":
			if !errors.Is(err, spec.ErrUnmanaged) || errors.Is(err, spec.ErrUnread) {
				t.Errorf("%s: unmanaged before, Movable %v now", h.Label, err)
			}
			continue
		case err != nil || switched != r.Switched || len(others) != len(r.Others):
			t.Errorf("%s: Movable %d others, switched %v, %v; the old reader %d, %v", h.Label, len(others), switched, err, len(r.Others), r.Switched)
			continue
		}
		for i, o := range others {
			want := r.Others[i]
			unreadAlike := want.Why != "" && strings.Contains(o.Unread, want.Why)
			if !same(useOf(o), want) && !unreadAlike {
				t.Errorf("%s: other %d is %+v, the old reader's %+v", h.Label, i, useOf(o), want)
			}
		}
		moved += len(others)
		if r.Use.Why != "" {
			continue
		}
		q, err := p.Reading(h.Label)
		if err != nil || !same(useOf(q), r.Use) {
			t.Errorf("%s: Reading %+v, %v; the old reader's use %+v", h.Label, useOf(q), err, r.Use)
		}
	}
	if moved == 0 {
		t.Error("no home had an account to move to: the fixture checked nothing of Movable's list")
	}
}
