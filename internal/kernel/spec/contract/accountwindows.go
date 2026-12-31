package contract

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// MachineAccounts checks spec.MachineAccounts: AccountWindows answers the
// rows told, whole; a row told otherwise is written over, one not told goes,
// another machine's stay, and rows the record would not keep are
// ErrRefusedRow and change nothing.
func MachineAccounts(t *testing.T, factory func(*testing.T) spec.MachineAccounts) {
	t.Helper()
	const box, one, shed = "box", "one", "shed"
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	pct, reset := 40.5, at.Add(time.Hour)
	own := spec.AccountWindow{Machine: box, Account: one, Since: at, ReadSince: at}
	week := spec.AccountWindow{Machine: box, Account: one, Window: spec.WindowSevenDay, Since: at}
	five := spec.AccountWindow{Machine: box, Account: one, Window: spec.WindowFiveHour, UsedPct: &pct, ResetsAt: &reset, Since: at}
	elsewhere := spec.AccountWindow{Machine: shed, Account: one, Since: at, Unread: "old"}
	held := func(machine string, want ...spec.AccountWindow) {
		t.Helper()
		got, err := r.AccountWindows(ctx, machine)
		if err != nil || !slices.EqualFunc(got, want, spec.AccountWindow.Same) {
			t.Errorf("%s has %+v (%v), want %+v", machine, got, err, want)
		}
	}
	show := func(machine string, rows ...spec.AccountWindow) {
		t.Helper()
		if err := r.ShowAccountWindows(ctx, machine, rows); err != nil {
			t.Fatal(err)
		}
	}
	show(shed, elsewhere)
	show(box, own, five, week)
	held(box, own, five, week)
	own.ReadSince, own.Unread = time.Time{}, "not whole"
	show(box, own, five)
	held(box, own, five)
	for _, bad := range [][]spec.AccountWindow{{own, own}, {elsewhere}, {{Machine: box, Since: at}}} {
		if err := r.ShowAccountWindows(ctx, box, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("showing %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	held(box, own, five)
	show(box)
	held(box)
	held(shed, elsewhere)
}

// ShowAccountWindows is spec.MachineAccounts'.
func (k *Kept) ShowAccountWindows(_ context.Context, machine string, rows []spec.AccountWindow) error {
	if err := errors.Join(k.Down, spec.CheckAccountWindows(machine, rows)); err != nil {
		return err
	}
	if k.accounts == nil {
		k.accounts = map[string][]spec.AccountWindow{}
	}
	kept := slices.Clone(rows)
	slices.SortFunc(kept, func(a, b spec.AccountWindow) int {
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.Window, b.Window))
	})
	k.accounts[machine] = kept
	return nil
}

// AccountWindows is spec.MachineAccounts'.
func (k *Kept) AccountWindows(_ context.Context, machine string) ([]spec.AccountWindow, error) {
	return slices.Clone(k.accounts[machine]), k.Down
}
