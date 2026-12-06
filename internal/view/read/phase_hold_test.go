package read

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/phase"
)

// A phase read that fails after one that worked keeps the one that worked,
// and says when it was read and why the latest did not.
//
// What it costs when this fails: a git show that times out blanks the
// header's phase to "—" over a phase the view read a minute before.
func TestAFailedPhaseReadKeepsTheLastGoodOne(t *testing.T) {
	now := time.Date(2026, 10, 22, 16, 0, 0, 0, time.UTC)
	fail := false
	r := New(Config{GitTTL: 30 * time.Second, Now: func() time.Time { return now },
		Phase: func(context.Context, *formation.Formation) phase.Reading {
			if fail {
				return phase.Reading{Configured: true, Err: errors.New("git show: context deadline exceeded")}
			}
			return phase.Reading{Configured: true, File: phase.File{Phase: "building"}}
		}})
	f := &formation.Formation{Project: "acme"}
	if rd, at, err := r.phase(context.Background(), f); err != nil || !at.IsZero() || rd.File.Phase != "building" {
		t.Fatalf("first read: %+v %v %v", rd, at, err)
	}
	read := now
	fail, now = true, now.Add(40*time.Second)
	rd, at, err := r.phase(context.Background(), f)
	if err == nil || !at.Equal(read) || rd.File.Phase != "building" || rd.Err != nil {
		t.Errorf("after a timeout: %+v as of %v, %v", rd, at, err)
	}
	ph, why := phaseOf(rd)
	if ph == nil || ph.Name != "building" || len(why) != 0 {
		t.Errorf("phaseOf: %+v %v", ph, why)
	}
}
