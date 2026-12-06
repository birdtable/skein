package guard

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A plan can hold a weekly window of its own for one model, beside the
// week every model shares: an agent on that model is held when its model's
// week is at the reserve, though the shared week has room, and an agent on
// any other model is not, since its first turn does not spend that window
// (#2065, G-632). Which window is a model's is the project's to say, by
// the window's name as the switcher reads it (Account.Scoped): the engine
// names no model (R7).

// weighFor is u weighed for s: the five-hour and the shared week, and, for
// an agent whose model Scoped maps to a window, that window too. A mapped
// window the reading could not read is unread, never 0; a window the
// account does not hold is no limit on it.
func (g *Account) weighFor(s contract.Start, u spec.AccountUse, now time.Time, reserve float64) weighed {
	w := weigh(u, now, reserve)
	name := g.Scoped[s.Model]
	if w.unread != "" || s.Model == "" || name == "" {
		return w
	}
	if u.ScopedWhy != "" {
		w.unread = fmt.Sprintf("%s's model-scoped weeks: %s", u.Label, u.ScopedWhy)
		return w
	}
	sc, ok := scopedNamed(u.Scoped, name)
	switch {
	case !ok:
		return w
	case sc.Pct == nil:
		w.unread = fmt.Sprintf("%s's %s week was not read", u.Label, name)
		return w
	}
	pct, window := *sc.Pct, name+" 7-day"
	w.peak = max(w.peak, pct)
	switch {
	case pct < reserve:
		return w
	case sc.Reset == nil:
		w.unread = fmt.Sprintf("%s is at %.0f%% of its %s limit, and its reset was not read", u.Label, pct, window)
		return w
	case !now.Before(*sc.Reset):
		return w // reset since the reading: the next reading says how it stands
	}
	if !w.full || sc.Reset.After(w.at) {
		w.pct, w.window, w.at = pct, window, *sc.Reset
	}
	w.full = true
	return w
}

// scopedNamed is the window in ws called name.
func scopedNamed(ws []spec.ScopedUse, name string) (spec.ScopedUse, bool) {
	for _, x := range ws {
		if x.Name == name {
			return x, true
		}
	}
	return spec.ScopedUse{}, false
}
