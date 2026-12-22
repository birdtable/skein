package account

import (
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Sight is the switcher at dir as the view reads it.
func Sight(dir string) (spec.SwitcherSight, error) {
	r, err := Read(dir)
	s := spec.SwitcherSight{SwitchPct: r.SwitchPct, Unread: r.Unread,
		OfHome: func(h spec.ConfigHome) (string, bool) {
			a, ok := r.AccountOf(h)
			if !ok {
				return "", false
			}
			return a.Label(), true
		},
		OfFolder: func(sessions, claudeHome string) (string, bool) {
			n := r.For(sessions, claudeHome)
			a, ok := r.Named(n)
			if !ok || n <= 0 {
				return "", false
			}
			return a.Label(), true
		}}
	if err != nil {
		s.Why = Pathless(err)
	}
	for _, a := range r.Accounts {
		row := spec.SwitcherRow{Label: a.Label(), SessionPct: a.SessionPct, WeekPct: a.WeekPct, SessionReset: a.SessionReset,
			WeekReset: a.WeekReset, ReadAt: a.ReadAt, Active: a.Active, Why: a.Why, ScopedWhy: a.ScopedWhy}
		for _, w := range a.Scoped {
			row.Scoped = append(row.Scoped, spec.SwitcherWindow{Name: w.Name, Pct: w.Pct, Reset: w.Reset})
		}
		s.Rows = append(s.Rows, row)
	}
	return s, err
}

// ownDir is Dir in the process's own environment, for the view, which a person
// runs.
func ownDir() (string, error) {
	e, err := environ.Own()
	if err != nil {
		return "", err
	}
	return Dir(e)
}

// Wire wires cswap's files as the build's spec.ViewAccounts.
func Wire() func() {
	return spec.RegisterViewAccounts(spec.ViewAccounts{Dir: ownDir, Read: Sight,
		Homes: func(d paths.Dirs, dir string, extra []spec.ExtraHome, def spec.Home) []spec.ConfigHome {
			var xs []Extra
			for _, x := range extra {
				xs = append(xs, Extra{Label: x.Label, Dir: x.Dir, Account: x.Account})
			}
			return OnMachine(d, dir, xs, def).Homes
		}})
}
