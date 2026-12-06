package cswap

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Reader is R4's account guard's reader (D23): the usage of the account a
// start, already matched to acct (Match), would run on, as src last read
// it, with the home acct names among the homes homes returns. A zero acct
// is a start whose account could not be matched: only the switcher is read,
// and the guard says why it was not matched. An error is a reading that
// could not be taken, its message the guard's reason. It never runs the
// switcher, never switches, and never opens a credential (R6).
func Reader(src Source, homes func() []spec.ConfigHome) func(ctx context.Context, acct spec.Account) (spec.AccountReading, error) {
	return func(ctx context.Context, acct spec.Account) (spec.AccountReading, error) {
		r, err := src.Read(ctx)
		switch {
		case errors.Is(err, ErrNoSwitcher):
			return spec.AccountReading{NoSwitcher: true}, nil
		case err != nil:
			return spec.AccountReading{}, fmt.Errorf("the account switcher could not be read: %w", err)
		}
		var hs []spec.ConfigHome
		if homes != nil {
			hs = homes()
		}
		if acct == (spec.Account{}) {
			return spec.AccountReading{}, nil
		}
		var h spec.ConfigHome
		for _, x := range hs {
			if x.Label == acct.Home {
				h = x
				break
			}
		}
		if h.Label == "" {
			return spec.AccountReading{}, fmt.Errorf("the config home %s is not among the machine's homes", acct.Home)
		}
		if h.Err != nil {
			return spec.AccountReading{}, fmt.Errorf("the config home %s could not be read: %w", h.Label, h.Err)
		}
		a, ok := r.AccountOf(h)
		switch {
		case ok:
		case h.Switched:
			return spec.AccountReading{}, fmt.Errorf("the switcher names no active account for %s", h.Label)
		default:
			return spec.AccountReading{Unmanaged: h.Label}, nil
		}
		out := spec.AccountReading{Switched: h.Switched, Use: use(a)}
		if h.Switched {
			for _, o := range r.Accounts {
				if o.Number != a.Number {
					out.Others = append(out.Others, use(o))
				}
			}
		}
		return out, nil
	}
}

func use(a Account) spec.AccountUse {
	return spec.AccountUse{Label: a.Label(), Why: a.Why, ReadAt: a.ReadAt,
		SessionPct: a.SessionPct, WeekPct: a.WeekPct, SessionReset: a.SessionReset, WeekReset: a.WeekReset, NoSession: a.NoSession,
		Scoped: scopedUse(a.Scoped), ScopedWhy: a.ScopedWhy}
}

// scopedUse is the scoped windows as the port carries them, each unread
// part left nil.
func scopedUse(in []Scoped) []spec.ScopedUse {
	if in == nil {
		return nil
	}
	out := make([]spec.ScopedUse, len(in))
	for i, s := range in {
		out[i] = spec.ScopedUse{Name: s.Name, Pct: s.Pct, Reset: s.Reset}
	}
	return out
}
