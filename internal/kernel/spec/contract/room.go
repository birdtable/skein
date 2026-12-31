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
// release of nothing is nil, and a holding the record would not keep, or a
// job slot's, which MachineSlots writes, is ErrRefusedRow.
func MachineRoom(t *testing.T, factory func(*testing.T) spec.MachineRoom) {
	t.Helper()
	const box = "box"
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	mem := spec.RoomHolding{Machine: box, Resource: spec.RoomMemory, Holder: builder, Project: fleet, Amount: 650 << 20, Since: at}
	login := spec.RoomHolding{Machine: box, Resource: spec.RoomLogin, Holder: builder, Project: fleet, Amount: 1, Since: at.Add(-time.Minute)}
	away := spec.RoomHolding{Machine: "other", Resource: spec.RoomLogin, Holder: hub, Project: fleet, Amount: 1, Since: at}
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
	for _, h := range []spec.RoomHolding{mem, login, away, more} {
		if err := r.HoldRoom(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	kept := mem
	kept.Amount = more.Amount
	held(box, login, kept)
	held("other", away)
	for range 2 {
		if err := r.ReleaseRoom(ctx, box, spec.RoomLogin, builder); err != nil {
			t.Fatal(err)
		}
	}
	held(box, kept)
	for _, bad := range []spec.RoomHolding{
		{Machine: box, Resource: "disk", Holder: "x", Amount: 1, Since: at},
		{Machine: box, Resource: spec.RoomMemory, Holder: "x", Amount: -1, Since: at},
		{Machine: box, Resource: spec.RoomMemory, Amount: 1, Since: at},
		{Machine: box, Resource: spec.RoomJobSlot, Holder: "check", Amount: 1, Since: at, Slot: spec.RoomSlot{Queue: "check", Number: spec.SlotWaits}},
	} {
		if err := r.HoldRoom(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("holding %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	if err := r.ReleaseRoom(ctx, box, spec.RoomJobSlot, "check"); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("releasing a job slot: %v, want ErrRefusedRow", err)
	}
	held(box, kept)
}

// SlotRoom is what keeps a machine's room and its job slots' rows.
type SlotRoom interface {
	spec.MachineRoom
	spec.MachineSlots
}

// MachineSlots checks spec.MachineSlots: RoomHeld answers the rows told,
// whole, and no other resource's or machine's row moves with them; a row told
// otherwise is written over, one not told goes, and rows with one the record
// would not keep, or a holder twice, are ErrRefusedRow and change nothing.
func MachineSlots(t *testing.T, factory func(*testing.T) SlotRoom) {
	t.Helper()
	const box, check = "box", "check"
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	mem := spec.RoomHolding{Machine: box, Resource: spec.RoomMemory, Holder: builder, Project: fleet, Amount: 1, Since: at}
	row := func(machine, holder string, amount int64, after time.Duration, s spec.RoomSlot) spec.RoomHolding {
		s.Queue = check
		return spec.RoomHolding{Machine: machine, Resource: spec.RoomJobSlot, Holder: holder, Amount: amount, Since: at.Add(after), Slot: s}
	}
	queue := row(box, check, 2, time.Minute, spec.RoomSlot{Number: spec.SlotWaits, ReadSince: at.Add(time.Hour)})
	holds := row(box, "check/0", 1, 2*time.Minute, spec.RoomSlot{Job: "race", Agent: builder, Kind: "builder", Priority: 5, PID: 41, Command: "go test ./..."})
	holds.Project = fleet
	waits := row(box, "check/waiting/42", 0, 3*time.Minute, spec.RoomSlot{Number: spec.SlotWaits, Job: check, PID: 42, Command: "make check"})
	away := row("other", check, 1, 0, spec.RoomSlot{Number: spec.SlotWaits, Unread: "no such folder"})
	held := func(machine string, want ...spec.RoomHolding) {
		t.Helper()
		got, err := r.RoomHeld(ctx, machine)
		if err != nil || !slices.EqualFunc(got, want, sameHolding) {
			t.Errorf("%s holds %+v (%v), want %+v", machine, got, err, want)
		}
	}
	show := func(machine string, rows ...spec.RoomHolding) {
		t.Helper()
		if err := r.ShowSlots(ctx, machine, rows); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.HoldRoom(ctx, mem); err != nil {
		t.Fatal(err)
	}
	show("other", away)
	show(box, queue, holds, waits)
	held(box, mem, queue, holds, waits)
	queue.Slot.ReadSince, queue.Slot.Unread = time.Time{}, "permission denied"
	holds.Slot.Command, holds.Since = "go vet ./...", at.Add(4*time.Minute)
	show(box, queue, holds)
	held(box, mem, queue, holds)
	for _, bad := range [][]spec.RoomHolding{{queue, queue}, {away}, {mem}, {queue, row(box, "", 1, 0, spec.RoomSlot{})},
		{{Machine: box, Resource: spec.RoomJobSlot, Holder: "check/1", Amount: 1, Since: at}}} {
		if err := r.ShowSlots(ctx, box, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("showing %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	held(box, mem, queue, holds)
	show(box)
	held(box, mem)
	held("other", away)
}

func sameHolding(a, b spec.RoomHolding) bool { return a.Same(b) }

// ShowSlots is spec.MachineSlots'.
func (k *Kept) ShowSlots(_ context.Context, machine string, rows []spec.RoomHolding) error {
	if err := errors.Join(k.Down, spec.CheckSlots(machine, rows)); err != nil {
		return err
	}
	k.room = slices.DeleteFunc(k.room, func(o spec.RoomHolding) bool {
		return o.Machine == machine && o.Resource == spec.RoomJobSlot
	})
	k.room = append(k.room, rows...)
	return nil
}

// HoldRoom is spec.MachineRoom's.
func (k *Kept) HoldRoom(_ context.Context, h spec.RoomHolding) error {
	if err := errors.Join(k.Down, h.CheckHeld()); err != nil {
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
	if err := errors.Join(k.Down, spec.CheckReleased(resource)); err != nil {
		return err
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
