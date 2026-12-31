//go:build cgo

package store

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Looks at one fleet put side by side leave the latest, and each that was
// refused is told a look as late as its own or later. One ahead of the clock
// is in no look's way.
//
// What it costs when this fails: a look put late moves the last one back, and
// the app shows a person what they have read already.
func TestALookIsToldTheLaterOneInItsWay(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			m := spec.AppLookMove{Project: "acme", At: at.Add(time.Duration(i*7%20) * time.Minute)}
			err := w.MoveAppLook(ctx, m)
			if way, _ := errors.AsType[*spec.AppLookInTheWay](err); err != nil && (way == nil || way.Project != "acme" || way.Held.Before(m.At)) {
				t.Errorf("a look at %s: %v, want it kept or a later one in its way", m.At, err)
			}
		})
	}
	wg.Wait()
	last := at.Add(19 * time.Minute)
	if got, err := w.AppLooked(ctx, "acme"); err != nil || !got.Equal(last) {
		t.Errorf("acme was last looked at %v (%v), want %v", got, err, last)
	}
	err := w.MoveAppLook(ctx, spec.AppLookMove{Project: "acme", At: at})
	if way, _ := errors.AsType[*spec.AppLookInTheWay](err); way == nil || !way.Held.Equal(last) {
		t.Errorf("an earlier look: %v, want the one at %s in its way", err, last)
	}

	if _, err := w.s.db.ExecContext(ctx, `UPDATE app_looks SET looked_at = ?`, time.Now().UTC().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := w.MoveAppLook(ctx, spec.AppLookMove{Project: "acme", At: last}); err != nil {
		t.Errorf("a look over one a day ahead: %v", err)
	}
	if got, err := w.AppLooked(ctx, "acme"); err != nil || !got.Equal(last) {
		t.Errorf("acme was last looked at %v (%v), want %v", got, err, last)
	}
}
