package contract

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// AppLooks checks spec.AppLooks: no look is the zero time, a look is held as
// put, an earlier one never moves it back, one ahead of the clock is held as
// now, and one with no time is refused.
func AppLooks(t *testing.T, factory func(*testing.T) spec.AppLooks) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 6, 3, 0, 0, 5000, time.UTC)
	held := func(want time.Time) {
		t.Helper()
		if got, err := r.AppLooked(ctx, "acme"); err != nil || !got.Equal(want) {
			t.Errorf("acme was last looked at %v (%v), want %v", got, err, want)
		}
	}
	held(time.Time{})
	for _, put := range []time.Time{at, at.Add(time.Hour), at.Add(time.Minute)} {
		if err := r.PutAppLook(ctx, "acme", put); err != nil {
			t.Fatal(err)
		}
	}
	held(at.Add(time.Hour))
	if err := r.PutAppLook(ctx, "acme", time.Time{}); err == nil {
		t.Error("a look with no time was held")
	}
	held(at.Add(time.Hour))
	before := time.Now()
	if err := r.PutAppLook(ctx, "acme", before.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// a database keeps microseconds
	if got, err := r.AppLooked(ctx, "acme"); err != nil || got.Before(before.Truncate(time.Microsecond)) || got.After(time.Now()) {
		t.Errorf("a look a day ahead is held as %v (%v), want no later than now", got, err)
	}
}

// PutAppLook is spec.AppLooks's.
func (k *Kept) PutAppLook(_ context.Context, project string, at time.Time) error {
	if k.Down != nil {
		return k.Down
	}
	if err := spec.CheckAppLook(project, at); err != nil {
		return err
	}
	if k.looks == nil {
		k.looks = map[string]time.Time{}
	}
	if next, moves := spec.NextAppLook(k.looks[project], at, time.Now()); moves {
		k.looks[project] = next
	}
	return nil
}

// AppLooked is spec.AppLooks's.
func (k *Kept) AppLooked(_ context.Context, project string) (time.Time, error) {
	return k.looks[project], k.Down
}
