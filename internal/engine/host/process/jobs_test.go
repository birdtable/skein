package process

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type jobbed struct {
	FleetDatabase
	rows []spec.JobState
}

func (j jobbed) Jobs() []spec.JobState { return j.rows }

type silent struct{ FleetDatabase }

// The Engine names each fleet's lanes after the fleet and says a database
// that does not tell its lanes is unread, not idle.
func TestTheEngineSaysEachFleetsJobs(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	f.dbs["skein"] = jobbed{rows: []spec.JobState{{Name: "writer"}, {Name: "intake"}}}
	f.dbs["ops"] = silent{}
	got := f.Jobs()
	var names []string
	for _, j := range got.Jobs {
		names = append(names, j.Name)
		if j.Name == "writer ops" && j.Unread == "" {
			t.Errorf("a database that says nothing is unread: %+v", j)
		}
	}
	if want := []string{"writer ops", "writer skein", "intake skein"}; len(names) != 3 || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] {
		t.Fatalf("jobs %v, want %v", names, want)
	}
	if got.HookP99MS != nil || got.Contract != spec.DoorVersion {
		t.Fatalf("no hook timings are held, so none is said: %+v", got)
	}
}
