package guard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MaxAge is how old cswap's usage reading may be before it is unread: the
// switcher refreshes it every few minutes while it runs.
const MaxAge = 30 * time.Minute

// DefaultReserve is the share of a window, in percent, at which a start is
// held when [guards] account_reserve does not say: the fleet keeps
// spending its accounts until every one is this full,
// and the last few percent are for a general question, never for long work.
const DefaultReserve = 95.0

// Account is the start's account check.
// cswap's switch line decides when to move to another account, and the
// guard does not borrow it: a start is held only when every account the
// switcher could move it to is at or above the reserve (machine.toml's
// [guards] account_reserve, 95 unless it says), in either window, and is
// queued until the first of them resets. A start whose account is pinned
// has no other to move to, and is held when its own is at the reserve. The
// guard asks the Accounts port (never a credential) for the account chosen
// for the start (Start.Acct), by its home, and the accounts its starts could
// move to; the window maths are its own (#2063).
// Where no reader is declared for the start's home, the machine has no
// switcher or the home is not one it manages, the guard does not apply and
// passes saying so; a declared reader that cannot be read
// refuses with what it could not read.
type Account struct {
	// Accounts is the port the readings come from, asked by the home's
	// label; a start whose account could not be matched (Start.PickErr) asks
	// for no home, "", which only a machine with no switcher answers.
	Accounts spec.Accounts
	// On is machine.toml's [guards] account, on unless turned off.
	On bool
	// Reserve is machine.toml's [guards] account_reserve, nil for
	// DefaultReserve.
	Reserve *float64
	// Scoped maps an agent's model to the name of the plan's weekly window
	// for that model, as the project's map writes both; nil weighs no
	// model's window (account_scoped.go).
	Scoped map[string]string
	Now    func() time.Time
}

// Name is "account".
func (*Account) Name() string { return "account" }

// LimitMark begins the reason of a start an account's limit holds back,
// "limit, until 14:40 today (5-hour window resets): ...", so what reads the
// ledger can tell a limit's hold from the others' (the view's top-bar mark).
const LimitMark = "limit, until "

func unreadV(format string, a ...any) contract.Verdict {
	return contract.Verdict{Refused: true, Unread: true, Reason: fmt.Sprintf(format, a...)}
}

// weighed is one account weighed against the reserve.
type weighed struct {
	label string
	// noSession is an account read with no five-hour window.
	noSession bool
	// unread is why the account could not be weighed, "" when it could.
	unread string
	// full is whether a window is at or above the reserve and has not reset.
	full bool
	// peak is the fuller of the two windows' shares.
	peak float64
	// For a full account: the window that frees it last, its share and its
	// reset, which is when the account has room again.
	pct    float64
	window string
	at     time.Time
}

func weigh(u spec.AccountUse, now time.Time, reserve float64) weighed {
	w := weighed{label: u.Label, noSession: u.NoSession}
	switch {
	case u.ReadAt == nil:
		w.unread = fmt.Sprintf("%s: %s", u.Label, first(u.Why, "the switcher has not read its usage"))
		return w
	case now.Sub(*u.ReadAt) > MaxAge:
		w.unread = fmt.Sprintf("%s's usage was read %s ago, more than %s", u.Label, now.Sub(*u.ReadAt).Round(time.Minute), MaxAge)
		return w
	case u.WeekPct == nil || (u.SessionPct == nil && !u.NoSession):
		w.unread = fmt.Sprintf("%s: %s", u.Label, first(u.Why, "a window was not read"))
		return w
	}
	type win struct {
		name  string
		pct   float64
		reset *time.Time
	}
	wins := []win{{"7-day", *u.WeekPct, u.WeekReset}}
	if !u.NoSession {
		wins = append([]win{{"5-hour", *u.SessionPct, u.SessionReset}}, wins...)
	}
	for _, x := range wins {
		w.peak = max(w.peak, x.pct)
		if x.pct < reserve {
			continue
		}
		if x.reset == nil {
			w.unread = fmt.Sprintf("%s is at %.0f%% of its %s limit, and its reset was not read", u.Label, x.pct, x.name)
			return w
		}
		if !now.Before(*x.reset) {
			continue // reset since the reading: the next reading says how it stands
		}
		// It has room once every window over the reserve has reset: the last.
		if !w.full || x.reset.After(w.at) {
			w.pct, w.window, w.at = x.pct, x.name, *x.reset
		}
		w.full = true
	}
	return w
}

// absent says, for an account read with no five-hour window, that it has none.
func (w weighed) absent() string {
	if w.noSession {
		return " (no five-hour window)"
	}
	return ""
}

// Check is the guard's answer for s. With s.PastLimit a full account passes
// and says so, and a start the flag would not have changed says it lifted
// nothing; a reading not taken still refuses.
func (g *Account) Check(ctx context.Context, s contract.Start) contract.Verdict {
	v := g.check(ctx, s)
	if s.PastLimit && !v.Refused && !v.PastLimit {
		v.Reason = "--past-limit lifted nothing: " + v.Reason
	}
	return v
}

func (g *Account) check(ctx context.Context, s contract.Start) contract.Verdict {
	if !g.On {
		return contract.Verdict{Off: true, Reason: "turned off in machine.toml ([guards] account = false)"}
	}
	a, v, ok := g.reading(s)
	if !ok {
		return v
	}
	now := g.Now()
	reserve := DefaultReserve
	if g.Reserve != nil {
		reserve = *g.Reserve
	}
	mine := g.weighFor(s, a.Use, now, reserve)
	switch {
	case mine.unread != "":
		return unreadV("%s", mine.unread)
	case !mine.full:
		return contract.Verdict{Reason: fmt.Sprintf("%s has room%s", mine.label, mine.absent())}
	}
	// This account is at the reserve. A pinned start has no other to go to.
	soonest := mine
	if a.Switched {
		var best *weighed
		var unread string
		for _, o := range a.Others {
			w := g.weighFor(s, o, now, reserve)
			switch {
			case w.unread != "":
				unread = first(unread, w.unread)
			case !w.full:
				if best == nil || w.peak < best.peak {
					best = &w
				}
			case w.at.Before(soonest.at):
				soonest = w
			}
		}
		if best != nil {
			// The switcher moves on at its own line; nothing here switches.
			return contract.Verdict{Reason: fmt.Sprintf("%s is at %.0f%% of its %s limit, and %s has the most room, at %.0f%%", mine.label, mine.pct, mine.window, best.label, best.peak)}
		}
		if unread != "" {
			return unreadV("%s", unread)
		}
	}
	until := soonest.at
	why := fmt.Sprintf("account_reserve is %.0f%%", reserve)
	if a.Switched && len(a.Others) > 0 {
		why = fmt.Sprintf("every account is at or above account_reserve, %.0f%%", reserve)
	}
	if s.PastLimit {
		return contract.Verdict{PastLimit: true,
			Reason: fmt.Sprintf("%s is at %.0f%% of its %s limit; past it by --past-limit", soonest.label, soonest.pct, soonest.window)}
	}
	return contract.Verdict{Refused: true, Until: &until,
		Reason: fmt.Sprintf("%s%s (%s window resets): %s is at %.0f%% of its %s limit, and %s",
			LimitMark, when(until, now), soonest.window, soonest.label, soonest.pct, soonest.window, why)}
}

// when is a reset in words that never read as another day's: "14:40Z today",
// or "Sat 1 Nov 13:59Z" for a later date, both in UTC.
func when(t, now time.Time) string {
	t, now = t.UTC(), now.UTC()
	if y, m, d := t.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return clock.HM(t) + " today"
	}
	return t.Format("Mon 2 Jan 15:04") + "Z"
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// reading is the port's answer for s's account, as the window maths weigh
// it, or the verdict that ends the check: a home no switcher manages (or a
// machine with none) does not apply, and says so; it is never an unread.
func (g *Account) reading(s contract.Start) (spec.AccountReading, contract.Verdict, bool) {
	if g.Accounts == nil {
		return spec.AccountReading{}, unreadV("no account reader is wired"), false
	}
	home := s.Acct.Home
	others, switched, err := g.Accounts.Movable(home)
	switch {
	case errors.Is(err, spec.ErrUnmanaged):
		return spec.AccountReading{}, contract.NotApplicable(reason(err, spec.ErrUnmanaged)), false
	case s.PickErr != nil:
		return spec.AccountReading{}, unreadV("which account %s runs on: %v", s.Agent, s.PickErr), false
	case err != nil:
		return spec.AccountReading{}, unreadV("%s", reason(err, spec.ErrUnread)), false
	}
	q, err := g.Accounts.Reading(home)
	switch {
	case err != nil:
		return spec.AccountReading{}, unreadV("%s", reason(err, spec.ErrUnread)), false
	case q.None:
		return spec.AccountReading{}, contract.NotApplicable(home + " has no limit to read"), false
	}
	a := spec.AccountReading{Switched: switched, Use: useOf(q)}
	for _, o := range others {
		a.Others = append(a.Others, useOf(o))
	}
	return a, contract.Verdict{}, true
}

// reason is err's words without the sentinel's own at their head.
func reason(err, sentinel error) string {
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}

// useOf is q as weigh reads it: each window read, with its reset, and when.
func useOf(q spec.Quota) spec.AccountUse {
	u := spec.AccountUse{Label: q.Label, NoSession: q.NoSession}
	if q.Scoped != nil {
		u.Scoped, u.ScopedWhy = q.Scoped.Windows, q.Scoped.Why
	}
	if q.Unread != "" {
		u.Why = strings.TrimPrefix(q.Unread, q.Label+": ")
		return u
	}
	if !q.ReadAt.IsZero() {
		at := q.ReadAt
		u.ReadAt = &at
	}
	u.SessionPct, u.SessionReset = window(q.FiveHour)
	u.WeekPct, u.WeekReset = window(q.SevenDay)
	return u
}

func window(w spec.Window) (*float64, *time.Time) {
	if !w.Read {
		return nil, nil
	}
	pct := w.Pct
	if w.Reset.IsZero() {
		return &pct, nil
	}
	at := w.Reset
	return &pct, &at
}
