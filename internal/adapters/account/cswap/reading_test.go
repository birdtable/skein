package cswap

import (
	"testing"
	"time"
)

// use carries an account's scoped windows and their why onto the port's
// AccountUse, by name, with each share and reset as read. A window whose
// share or reset the reading did not hold stays nil, never 0. An account
// whose scoped list could not be read carries none, with the why.
//
// What it costs when this fails: the guard and the plan read no account's
// model week, so an agent on the scoped model starts on an account whose
// week is spent; or an unread share reads as 0% and looks like room.
func TestUseCarriesTheScopedWindows(t *testing.T) {
	t.Parallel()
	pct := 99.0
	reset := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	a := Account{Name: "work", Scoped: []Scoped{
		{Name: "fable", Pct: &pct, Reset: &reset},
		{Name: "sonnet"},
	}}
	u := use(a)
	if len(u.Scoped) != 2 {
		t.Fatalf("Scoped: %d windows, want 2", len(u.Scoped))
	}
	f := u.Scoped[0]
	if f.Name != "fable" || f.Pct == nil || *f.Pct != 99 || f.Reset == nil || !f.Reset.Equal(reset) {
		t.Errorf("the fable window: %+v, want 99%% resetting %v", f, reset)
	}
	s := u.Scoped[1]
	if s.Name != "sonnet" {
		t.Errorf("the second window is %q, want sonnet", s.Name)
	}
	if s.Pct != nil {
		t.Errorf("an unread share reads %v, want unread", *s.Pct)
	}
	if s.Reset != nil {
		t.Errorf("an unread reset reads %v, want unread", *s.Reset)
	}
	if u.ScopedWhy != "" {
		t.Errorf("ScopedWhy %q on a read list", u.ScopedWhy)
	}
	bad := use(Account{Name: "work", ScopedWhy: "scoped window 1 has no name"})
	if bad.Scoped != nil || bad.ScopedWhy != "scoped window 1 has no name" {
		t.Errorf("an unread scoped list: %+v %q, want none with its why", bad.Scoped, bad.ScopedWhy)
	}
}
