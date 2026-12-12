package contract

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The probe names the contract puts and reads.
const (
	probeDisk   = "disk"
	probeBackup = "backup"
)

// ProbeRecord checks spec.ProbeRecord: a probe's state is held until put
// again, one a name and each project's alone, the failure episode's start
// reads back as put and clears when put without it, and a state with no name
// or no run time is refused.
func ProbeRecord(t *testing.T, factory func(*testing.T) spec.ProbeRecord) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 12, 19, 50, 0, 0, time.UTC)
	disk := spec.ProbeState{Name: probeDisk, LastRun: at}
	held := func(project string, want ...spec.ProbeState) {
		t.Helper()
		got, err := r.Probes(ctx, project)
		if err != nil || !slices.EqualFunc(got, want, func(a, b spec.ProbeState) bool { return a == b }) {
			t.Errorf("%s's probes %+v (%v), want %+v", project, got, err, want)
		}
	}
	held("acme")
	failing := spec.ProbeState{Name: probeDisk, LastRun: at.Add(10 * time.Minute), FailingSince: at.Add(10 * time.Minute), Code: 2, Output: "disk full", Unread: 1, Why: "timed out"}
	for _, s := range []spec.ProbeState{{Name: probeBackup, LastRun: at}, disk, failing} {
		if err := r.PutProbe(ctx, "acme", s); err != nil {
			t.Fatalf("put %+v: %v", s, err)
		}
	}
	held("acme", spec.ProbeState{Name: probeBackup, LastRun: at}, failing)
	held("tidy")
	if err := r.PutProbe(ctx, "acme", disk); err != nil {
		t.Fatal(err)
	}
	held("acme", spec.ProbeState{Name: probeBackup, LastRun: at}, disk)
	for _, bad := range []spec.ProbeState{{LastRun: at}, {Name: probeDisk}, {Name: probeDisk, LastRun: at, Unread: -1}} {
		if err := r.PutProbe(ctx, "acme", bad); err == nil {
			t.Errorf("the state %+v was recorded", bad)
		}
	}
}

// PutProbe is spec.ProbeRecord's.
func (k *Kept) PutProbe(_ context.Context, project string, s spec.ProbeState) error {
	if err := errors.Join(k.Down, s.Check()); err != nil {
		return err
	}
	if k.probes == nil {
		k.probes = map[string][]spec.ProbeState{}
	}
	all := append(slices.DeleteFunc(k.probes[project], func(o spec.ProbeState) bool { return o.Name == s.Name }), s)
	slices.SortFunc(all, func(a, b spec.ProbeState) int { return strings.Compare(a.Name, b.Name) })
	k.probes[project] = all
	return nil
}

// Probes is spec.ProbeRecord's.
func (k *Kept) Probes(_ context.Context, project string) ([]spec.ProbeState, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	return slices.Clone(k.probes[project]), nil
}
