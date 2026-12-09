package cswap

import (
	"fmt"
	"strings"
)

// Windows is each account's windows, one line an account: "one-a: 7-day
// 10%, plan-a 7-day 97%".
func (r Report) Windows() []string {
	out := make([]string, 0, len(r.Accounts))
	for _, a := range r.Accounts {
		out = append(out, a.Label()+": "+strings.Join(a.Windows(), ", "))
	}
	return out
}

// Windows is each limit window the reading holds of a, named as the plan
// names it when it holds a start: "5-hour 40%", "7-day 10%", and each
// model-scoped week by its name, "plan-a 7-day 97%". A window not read
// says so, never 0 (R5); a five-hour window the plan does not have is left
// out, and scoped weeks that could not be read are one entry saying why.
func (a Account) Windows() []string {
	var out []string
	if !a.NoSession {
		out = append(out, windowSays("5-hour", a.SessionPct))
	}
	out = append(out, windowSays("7-day", a.WeekPct))
	if a.ScopedWhy != "" {
		return append(out, "scoped weeks not read: "+a.ScopedWhy)
	}
	for _, s := range a.Scoped {
		out = append(out, windowSays(s.Name+" 7-day", s.Pct))
	}
	return out
}

// windowSays is one window, "7-day 10%", or "7-day not read".
func windowSays(name string, pct *float64) string {
	if pct == nil {
		return name + " not read"
	}
	return fmt.Sprintf("%s %.0f%%", name, *pct)
}
