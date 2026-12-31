package spec

import (
	"context"
	"fmt"
	"time"
)

// An AccountWindow is one row of the record's account_windows: one usage
// window of an account on a machine as the switcher last read it, or, with no
// Window, the account itself.
type AccountWindow struct {
	Machine string
	Account string // the switcher's label, never an email
	Window  string // "" for the account's own row
	UsedPct *float64
	// ResetsAt is when the window starts again; it and UsedPct are nil where
	// not read, never 0.
	ResetsAt *time.Time
	Since    time.Time // when the row last changed
	// ReadSince is, on the account's own row, since when the running Engine
	// has read it without a break, zero while it can't; Unread says why.
	ReadSince time.Time
	Unread    string
}

// The two windows every account has; a model's week goes by the name the
// switcher gives it.
const (
	WindowFiveHour = "five_hour"
	WindowSevenDay = "seven_day"
)

// Same is whether a and b say the same.
func (a AccountWindow) Same(b AccountWindow) bool {
	eqPct := a.UsedPct == nil && b.UsedPct == nil || a.UsedPct != nil && b.UsedPct != nil && *a.UsedPct == *b.UsedPct
	eqReset := a.ResetsAt == nil && b.ResetsAt == nil || a.ResetsAt != nil && b.ResetsAt != nil && a.ResetsAt.Equal(*b.ResetsAt)
	return a.Machine == b.Machine && a.Account == b.Account && a.Window == b.Window && eqPct && eqReset &&
		a.Since.Equal(b.Since) && a.ReadSince.Equal(b.ReadSince) && a.Unread == b.Unread
}

// CheckAccountWindows refuses rows ShowAccountWindows would not keep whole,
// as ErrRefusedRow.
func CheckAccountWindows(machine string, rows []AccountWindow) error {
	seen := map[[2]string]bool{}
	for _, r := range rows {
		key := [2]string{r.Account, r.Window}
		if machine == "" || r.Machine != machine || r.Account == "" || r.Since.IsZero() || seen[key] {
			return fmt.Errorf("%w: %s's account windows are its own, each account's window once: %+v", ErrRefusedRow, machine, r)
		}
		seen[key] = true
	}
	return nil
}

// MachineAccounts is each account's usage windows, kept in the machine's
// database. ShowAccountWindows makes them rows, all at once: a row that says
// the same is not written, and one not among rows goes.
type MachineAccounts interface { //nolint:iface // port: the store implements it and engine/host/process writes through it, outside spec
	ShowAccountWindows(ctx context.Context, machine string, rows []AccountWindow) error
	AccountWindows(ctx context.Context, machine string) ([]AccountWindow, error)
}
