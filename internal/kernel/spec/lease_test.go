package spec

import (
	"context"
	"errors"
	"testing"
)

// fakeLease records the order of its calls and holds each slot for one
// holder.
type fakeLease struct {
	held  map[string]string
	order []string
}

func (f *fakeLease) Take(_ context.Context, slot, holder string) error {
	if f.held == nil {
		f.held = map[string]string{}
	}
	if h, ok := f.held[slot]; ok && h != holder {
		return ErrHeld
	}
	f.held[slot] = holder
	f.order = append(f.order, "take "+slot+" "+holder)
	return nil
}

func (f *fakeLease) Release(_ context.Context, slot, holder string) error {
	if f.held[slot] == holder {
		delete(f.held, slot)
	}
	f.order = append(f.order, "release "+slot+" "+holder)
	return nil
}

var _ Lease = (*fakeLease)(nil)

// A lease taken before a start and released after its close is recorded in
// that order, a held slot refuses another holder, and a release frees it.
func TestFakeLease(t *testing.T) {
	ctx := context.Background()
	f := &fakeLease{}
	var l Lease = f

	if err := l.Take(ctx, "acme:builder-2", "start-1"); err != nil {
		t.Fatalf("Take = %v", err)
	}
	if err := l.Take(ctx, "acme:builder-2", "start-2"); !errors.Is(err, ErrHeld) {
		t.Fatalf("Take of a held slot = %v, want ErrHeld", err)
	}
	if err := l.Release(ctx, "acme:builder-2", "start-2"); err != nil {
		t.Fatalf("Release by another = %v", err)
	}
	if _, ok := f.held["acme:builder-2"]; !ok {
		t.Fatal("a release by another holder freed the slot")
	}
	if err := l.Release(ctx, "acme:builder-2", "start-1"); err != nil {
		t.Fatalf("Release = %v", err)
	}
	if _, ok := f.held["acme:builder-2"]; ok {
		t.Fatal("Release did not free the slot")
	}
	if err := l.Take(ctx, "acme:builder-2", "start-2"); err != nil {
		t.Fatalf("Take after release = %v", err)
	}

	want := []string{
		"take acme:builder-2 start-1",
		"release acme:builder-2 start-2",
		"release acme:builder-2 start-1",
		"take acme:builder-2 start-2",
	}
	if len(f.order) != len(want) {
		t.Fatalf("order = %v, want %v", f.order, want)
	}
	for i := range want {
		if f.order[i] != want[i] {
			t.Errorf("order[%d] = %q, want %q", i, f.order[i], want[i])
		}
	}
}
