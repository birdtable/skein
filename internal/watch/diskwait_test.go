package watch

import (
	"testing"
	"time"
)

// What it costs when this fails: jobs wait on a full disk all night and the
// lead hears nothing (#3475).
func TestAJobWaitingOnTheDiskIsTheLeadsFinding(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	got := Assess(Agent{Name: "builder", Parent: "hub", DiskWait: true}, nil, now, Defaults)
	var f Finding
	for _, x := range got {
		if x.Kind == DiskWait {
			f = x
		}
	}
	if f.Lead != "hub" || f.Operator {
		t.Fatalf("findings %+v, want one for hub", got)
	}
	later := Assess(Agent{Name: "builder", Parent: "hub", DiskWait: true}, nil, now.Add(time.Hour), Defaults)
	if len(later) == 0 || later[0].Key() != f.Key() {
		t.Errorf("an hour on is a new episode: %+v", later)
	}
}
