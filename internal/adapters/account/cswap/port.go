package cswap

// cswap through the Accounts port: a
// config home's account read from the switcher's files, by the home's
// label; a subscription class for each home; and what paid for a session,
// from the home its binding names. It reads sequence.json,
// cache/usage.json and settings.json only, never a credential, and
// keeps what it could not read apart from 0.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Units is what a subscription's basis is counted in: the share of its
// windows, in percent.
const Units = "pct"

// The windows a Quota names in its Confidence: the one nearer its limit.
const (
	FiveHour = "five_hour"
	SevenDay = "seven_day"
)

// Port is cswap's files through spec.Accounts.
type Port struct {
	// Src is where the switcher is read, cswap's files on a machine.
	Src Source
	// Homes are the machine's config homes.
	Homes func() []spec.ConfigHome
	// HomeOf is the label of the home a session's binding names,
	// "" where the binding names none.
	HomeOf func(session string) (string, error)
}

var _ spec.Accounts = (*Port)(nil)

// unread is ErrUnread with why.
func unread(format string, a ...any) error {
	return fmt.Errorf("%w: %s", spec.ErrUnread, fmt.Sprintf(format, a...))
}

func (p *Port) homes() []spec.ConfigHome {
	if p.Homes == nil {
		return nil
	}
	return p.Homes()
}

// Reading is the room of the account the home labelled label runs on now,
// as the switcher last read it: the window nearer its limit, five hours
// or the week, its share Used of a Limit of 100 and its reset, the window
// named in Confidence. A machine with no switcher, or a home the switcher
// does not manage, is none: no limit for cswap to read. What could not be
// read, the switcher, the home or the account's usage, is unread with why,
// never 0.
func (p *Port) Reading(label string) (spec.Quota, error) {
	r, err := p.Src.Read(context.Background())
	switch {
	case errors.Is(err, ErrNoSwitcher):
		return spec.Quota{None: true}, nil
	case err != nil:
		return spec.Quota{}, unread("the account switcher could not be read: %v", err)
	}
	h, ok := homeNamed(p.homes(), label)
	switch {
	case !ok:
		return spec.Quota{}, unread("the config home %q is not among the machine's homes", label)
	case h.Err != nil:
		return spec.Quota{}, unread("the config home %s could not be read: %v", label, h.Err)
	}
	a, ok := r.AccountOf(h)
	switch {
	case ok:
		return quotaOf(label, a)
	case h.Switched:
		return spec.Quota{}, unread("the switcher names no active account for %s", label)
	}
	return spec.Quota{None: true}, nil
}

// quotaOf is a's room, or unread where the switcher did not read it.
func quotaOf(label string, a Account) (spec.Quota, error) {
	if a.Why != "" || a.WeekPct == nil {
		why := a.Why
		if why == "" {
			why = "the reading holds no weekly window"
		}
		return spec.Quota{}, unread("%s's account %s: %s", label, a.Label(), why)
	}
	pct, reset, window := *a.WeekPct, a.WeekReset, SevenDay
	if a.SessionPct != nil && *a.SessionPct >= pct {
		pct, reset, window = *a.SessionPct, a.SessionReset, FiveHour
	}
	q := spec.Quota{Used: pct, Limit: 100, Confidence: window, Label: a.Label(), NoSession: a.NoSession,
		FiveHour: windowOf(a.SessionPct, a.SessionReset), SevenDay: windowOf(a.WeekPct, a.WeekReset)}
	if a.Scoped != nil || a.ScopedWhy != "" {
		q.Scoped = &spec.ScopedWeeks{Windows: scopedUse(a.Scoped), Why: a.ScopedWhy}
	}
	if reset != nil {
		q.ResetAt = *reset
	}
	if a.ReadAt != nil {
		q.ReadAt = *a.ReadAt
	}
	return q, nil
}

// windowOf is a window as cswap read it: unread where its share was not.
func windowOf(pct *float64, reset *time.Time) spec.Window {
	if pct == nil {
		return spec.Window{}
	}
	w := spec.Window{Read: true, Pct: *pct}
	if reset != nil {
		w.Reset = *reset
	}
	return w
}

// Movable is, for the home labelled label, every other account the switcher
// holds, each read as Reading reads it and an unread one listed with why,
// and whether the switcher rewrites that home's login: a home it does not
// is pinned to its account, with none to move to. A machine with no
// switcher, or a home it does not manage, is ErrUnmanaged.
func (p *Port) Movable(label string) ([]spec.Quota, bool, error) {
	r, err := p.Src.Read(context.Background()) //nolint:forbidigo // the port takes no context, as Reading's read does
	switch {
	case errors.Is(err, ErrNoSwitcher):
		return nil, false, fmt.Errorf("%w: no account switcher on this machine", spec.ErrUnmanaged)
	case err != nil:
		return nil, false, unread("the account switcher could not be read: %v", err)
	}
	h, ok := homeNamed(p.homes(), label)
	switch {
	case !ok:
		return nil, false, unread("the config home %q is not among the machine's homes", label)
	case h.Err != nil:
		return nil, false, unread("the config home %s could not be read: %v", label, h.Err)
	}
	a, ok := r.AccountOf(h)
	switch {
	case !ok && h.Switched:
		return nil, false, unread("the switcher names no active account for %s", label)
	case !ok:
		return nil, false, fmt.Errorf("%w: %s is not an account cswap manages", spec.ErrUnmanaged, label)
	case !h.Switched:
		return nil, false, nil
	}
	var out []spec.Quota
	for _, o := range r.Accounts {
		if o.Number == a.Number {
			continue
		}
		q, err := quotaOf(label, o)
		if err != nil {
			q = spec.Quota{Label: o.Label(), Unread: fmt.Sprintf("%s: %s", o.Label(), first(o.Why, "a window was not read"))}
		}
		out = append(out, q)
	}
	return out, true, nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Classes are a subscription class for each of the machine's homes, in
// their order.
func (p *Port) Classes() []spec.Class {
	var out []spec.Class
	for _, h := range p.homes() {
		out = append(out, classOf(h.Label))
	}
	return out
}

// Basis is what paid for session: the subscription of the home its binding
// names, counted in its windows' share. A binding that cannot be read,
// names no home, or names one the machine does not have is unread.
func (p *Port) Basis(session string) (spec.Basis, error) {
	if p.HomeOf == nil {
		return spec.Basis{}, unread("no binding is read for session %s", session)
	}
	label, err := p.HomeOf(session)
	switch {
	case err != nil:
		return spec.Basis{}, unread("session %s's binding could not be read: %v", session, err)
	case label == "":
		return spec.Basis{}, unread("session %s's binding names no config home", session)
	}
	if _, ok := homeNamed(p.homes(), label); !ok {
		return spec.Basis{}, unread("session %s's home %q is not among the machine's homes", session, label)
	}
	return spec.Basis{Class: classOf(label), Units: Units}, nil
}
