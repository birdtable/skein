package claude

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/adapters/proc"
)

// A listed idle session is given its record's time only where the record
// says idle too.
//
// What it costs when this fails: a busy record's time dates a listed idle,
// which then outranks the hooks, and a working agent reads as idle.
func TestAListedIdleIsNotDatedByABusyRecord(t *testing.T) { //nolint:paralleltest // serial: fake sets variables of the process
	fake(t)
	for status, want := range map[string]int64{"busy": 0, "idle": 9000} {
		d := home(t, `[{"pid":4101,"sessionId":"`+sidHub+`","cwd":"/x","status":"idle","startedAt":1}]`,
			map[string]string{"4101.json": `{"pid":4101,"sessionId":"` + sidHub + `","cwd":"/x","status":"` + status + `","statusUpdatedAt":9000,"startedAt":1}`}, "")
		l := List(context.Background(), nil, proc.Alive, []Home{{Label: "default", Dir: d}})
		if len(l.Reads) != 1 || l.Reads[0].Record.StatusUpdatedAt != want {
			t.Errorf("a %s record: %+v, want the time %d", status, l.Reads, want)
		}
	}
}
