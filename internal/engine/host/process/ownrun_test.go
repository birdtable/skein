package process

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine says its own run: since when, who started it, whether the login
// service brings it back, and how long it was down before.
//
// What it costs when this fails: a person who started the Engine by hand
// believes it comes back at login, and finds it gone after a restart.
func TestTheEngineSaysItsOwnRun(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		by   string
		gap  bool
	}{
		{name: "by hand, first start", by: spec.EngineStartedByHand},
		{name: "by the service, after a stop", by: spec.EngineStartedByService, gap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := at
			f := NewFleets(func() time.Time { return now })
			f.machine, f.host = &machineDB{}, "box"
			if tc.gap {
				_, stopped, _ := f.recordsRun(t.Context(), Config{Machine: "box"}, func() time.Time { return now })
				now = at.Add(time.Hour)
				stopped(nil)
				now = at.Add(3 * time.Hour)
			}
			f.recordsRun(t.Context(), Config{Machine: "box", StartedBy: tc.by}, func() time.Time { return now })
			got, err := f.OwnRun(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !got.StartedAt.Equal(now) || got.StartedBy != tc.by || got.AtLogin != (tc.by == spec.EngineStartedByService) {
				t.Errorf("read %+v", got)
			}
			if !tc.gap {
				if got.Gap != nil {
					t.Errorf("a first start has a gap: %+v", got.Gap)
				}
				return
			}
			if got.Gap == nil || !got.Gap.From.Equal(at.Add(time.Hour)) || !got.Gap.To.Equal(now) {
				t.Errorf("gap %+v, want %s to %s", got.Gap, at.Add(time.Hour), now)
			}
		})
	}
}
