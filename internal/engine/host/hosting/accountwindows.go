package hosting

import (
	"cmp"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Why an account's rows are kept as last read: constant words, so a row is
// not written again while nothing changes.
const (
	accountsUnread = "the account switcher can't be read"
	accountPartly  = "the switcher's reading of this account is not whole"
	accountOld     = "the switcher's reading of this account is old"
)

// resetDrift is how far two readings of one reset may differ and still be it.
const resetDrift = time.Minute

// AccountRows are machine's account_windows rows as sight reads the switcher
// now, sorted by account and window, beside the rows it last had, last. An
// account that can't be read, or whose reading is over maxAge old, keeps its
// windows as last read, never 0 (R5); with unread, that the whole switcher
// can't be read, every account does.
func AccountRows(machine string, sight spec.SwitcherSight, unread bool, last []spec.AccountWindow, now time.Time, maxAge time.Duration) []spec.AccountWindow {
	a := accountSight{machine: machine, now: now, last: last, had: map[accountWindow]spec.AccountWindow{}}
	for _, r := range last {
		a.had[accountWindow{r.Account, r.Window}] = r
	}
	if unread {
		for _, r := range last {
			if r.Window == "" {
				a.own(r.Account, accountsUnread)
				a.keeps(r.Account, func(string) bool { return true })
			}
		}
	} else {
		seen := map[string]bool{}
		for _, row := range sight.Rows {
			if row.Label != "" && !seen[row.Label] {
				seen[row.Label] = true
				a.account(row, maxAge)
			}
		}
	}
	slices.SortFunc(a.out, func(x, y spec.AccountWindow) int {
		return cmp.Or(cmp.Compare(x.Account, y.Account), cmp.Compare(x.Window, y.Window))
	})
	return a.out
}

type accountWindow struct{ account, window string }

// accountSight is one reading's rows as AccountRows gathers them.
type accountSight struct {
	machine string
	now     time.Time
	last    []spec.AccountWindow
	had     map[accountWindow]spec.AccountWindow
	out     []spec.AccountWindow
}

// add appends r, or the row last had where that says the same but for since.
func (a *accountSight) add(r spec.AccountWindow) {
	if old, ok := a.had[accountWindow{r.Account, r.Window}]; ok {
		if r.ResetsAt != nil && old.ResetsAt != nil && r.ResetsAt.Sub(*old.ResetsAt).Abs() < resetDrift {
			r.ResetsAt = old.ResetsAt
		}
		same := r
		same.Since = old.Since
		if same.Same(old) {
			r = old
		}
	}
	a.out = append(a.out, r)
}

// keeps adds the windows of account last had that out lacks, those of which
// only has.
func (a *accountSight) keeps(account string, only func(window string) bool) {
	for _, r := range a.last {
		if r.Account == account && r.Window != "" && only(r.Window) && !slices.ContainsFunc(a.out, func(o spec.AccountWindow) bool {
			return o.Account == account && o.Window == r.Window
		}) {
			a.out = append(a.out, r)
		}
	}
}

// own adds account's own row, why being why it is unread.
func (a *accountSight) own(account, why string) {
	r := spec.AccountWindow{Machine: a.machine, Account: account, Since: a.now, Unread: why}
	if why == "" {
		r.ReadSince = a.now
		if old, ok := a.had[accountWindow{account, ""}]; ok && !old.ReadSince.IsZero() {
			r.ReadSince = old.ReadSince
		}
	}
	a.add(r)
}

// account adds the rows of one account the switcher has.
func (a *accountSight) account(row spec.SwitcherRow, maxAge time.Duration) {
	why := ""
	switch {
	case row.ReadAt == nil || row.Why != "":
		why = accountPartly
	case a.now.Sub(*row.ReadAt) > maxAge:
		why = accountOld
	}
	a.own(row.Label, why)
	window := func(name string, pct *float64, reset *time.Time) {
		if old, ok := a.had[accountWindow{row.Label, name}]; ok && why == accountPartly && pct == nil {
			a.out = append(a.out, old)
			return
		}
		a.add(spec.AccountWindow{Machine: a.machine, Account: row.Label, Window: name, UsedPct: pct, ResetsAt: reset, Since: a.now})
	}
	window(spec.WindowFiveHour, row.SessionPct, row.SessionReset)
	window(spec.WindowSevenDay, row.WeekPct, row.WeekReset)
	for _, s := range row.Scoped {
		if s.Name != "" && s.Name != spec.WindowFiveHour && s.Name != spec.WindowSevenDay {
			window(s.Name, s.Pct, s.Reset)
		}
	}
	if row.ScopedWhy != "" {
		a.keeps(row.Label, func(w string) bool { return w != spec.WindowFiveHour && w != spec.WindowSevenDay })
	}
}
