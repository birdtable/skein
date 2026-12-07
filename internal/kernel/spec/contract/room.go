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

// MachineRoom checks spec.MachineRoom: a holding is kept until released, a
// hold said again keeps one row and its first Since with its new amount,
// the holdings come back the oldest first and each machine's alone, a
// release of nothing is nil, and a holding the record would not keep is
// ErrRefusedRow.
func MachineRoom(t *testing.T, factory func(*testing.T) spec.MachineRoom) {
	t.Helper()
	const box = "box"
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	mem := spec.RoomHolding{Machine: box, Resource: spec.RoomMemory, Holder: builder, Project: fleet, Amount: 650 << 20, Since: at}
	slot := spec.RoomHolding{Machine: box, Resource: spec.RoomJobSlot, Holder: "check", Amount: 1, Since: at.Add(-time.Minute)}
	away := spec.RoomHolding{Machine: "other", Resource: spec.RoomLogin, Holder: "hub", Project: fleet, Amount: 1, Since: at}
	held := func(machine string, want ...spec.RoomHolding) {
		t.Helper()
		got, err := r.RoomHeld(ctx, machine)
		if err != nil || !slices.EqualFunc(got, want, sameHolding) {
			t.Errorf("%s holds %+v (%v), want %+v", machine, got, err, want)
		}
	}
	held(box)
	more := mem
	more.Amount, more.Since = 700<<20, at.Add(time.Hour)
	for _, h := range []spec.RoomHolding{mem, slot, away, more} {
		if err := r.HoldRoom(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	kept := mem
	kept.Amount = more.Amount
	held(box, slot, kept)
	held("other", away)
	for range 2 {
		if err := r.ReleaseRoom(ctx, box, spec.RoomJobSlot, "check"); err != nil {
			t.Fatal(err)
		}
	}
	held(box, kept)
	for _, bad := range []spec.RoomHolding{
		{Machine: box, Resource: "disk", Holder: "x", Amount: 1, Since: at},
		{Machine: box, Resource: spec.RoomMemory, Holder: "x", Amount: -1, Since: at},
		{Machine: box, Resource: spec.RoomMemory, Amount: 1, Since: at},
	} {
		if err := r.HoldRoom(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("holding %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	held(box, kept)
}

func sameHolding(a, b spec.RoomHolding) bool {
	return a.Machine == b.Machine && a.Resource == b.Resource && a.Holder == b.Holder && a.Project == b.Project &&
		a.Amount == b.Amount && a.Since.Equal(b.Since)
}

// HoldRoom is spec.MachineRoom's.
func (k *Kept) HoldRoom(_ context.Context, h spec.RoomHolding) error {
	if err := errors.Join(k.Down, h.Check()); err != nil {
		return err
	}
	same := func(o spec.RoomHolding) bool {
		return o.Machine == h.Machine && o.Resource == h.Resource && o.Holder == h.Holder
	}
	if i := slices.IndexFunc(k.room, same); i >= 0 {
		h.Since = k.room[i].Since
		k.room[i] = h
		return nil
	}
	k.room = append(k.room, h)
	return nil
}

// ReleaseRoom is spec.MachineRoom's.
func (k *Kept) ReleaseRoom(_ context.Context, machine, resource, holder string) error {
	if k.Down != nil {
		return k.Down
	}
	k.room = slices.DeleteFunc(k.room, func(o spec.RoomHolding) bool {
		return o.Machine == machine && o.Resource == resource && o.Holder == holder
	})
	return nil
}

// RoomHeld is spec.MachineRoom's.
func (k *Kept) RoomHeld(_ context.Context, machine string) ([]spec.RoomHolding, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	var out []spec.RoomHolding
	for _, h := range k.room {
		if h.Machine == machine {
			out = append(out, h)
		}
	}
	slices.SortStableFunc(out, func(a, b spec.RoomHolding) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Resource, b.Resource), cmp.Compare(a.Holder, b.Holder))
	})
	return out, nil
}
