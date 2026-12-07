package door

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's queue rows and its timers go to its one writer through the
// door: a row put with no seq reads back as the fleet's open row, at its
// next seq, and a timer is set; a fleet not owned is refused both ways,
// and a request of another contract writes nothing.
//
// What it costs when this fails: the Orchestrator's queue never reaches
// the fleet's database, or lands in another fleet's.
func TestTheDoorKeepsAFleetsQueueAndTimers(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := strconv.Itoa(spec.ContractVersion)
	row := `{"contract":` + c + `,"project":"acme","seq":0,"action":"start","agent":"builder-2","machine":"box",` +
		`"not_before":"2026-12-07T10:00:00Z","state":"waiting","attempts":0,"created_at":"2026-12-07T09:00:00Z"}`
	if code, body := call(t, h, http.MethodPost, QueueRowPath, row); code != http.StatusOK {
		t.Fatalf("a queue row: %d %s", code, body)
	}
	code, body := call(t, h, http.MethodPost, QueueOpenPath, `{"contract":`+c+`,"project":"acme"}`)
	var m spec.EngineQueue
	if err := json.Unmarshal([]byte(body), &m); code != http.StatusOK || err != nil {
		t.Fatalf("the read: %d %s (%v)", code, body, err)
	}
	if got := m.Queued(); len(got) != 1 || got[0].Seq != 1 || got[0].Agent != "builder-2" || got[0].NotBefore.IsZero() {
		t.Errorf("acme's open rows are %+v, want builder-2's start at seq 1, not before 10:00", got)
	}
	timer := `{"contract":` + c + `,"project":"acme","name":"round","every_us":60000000,"fires_at":"2026-12-07T09:01:00Z","action":"round"}`
	if code, body := call(t, h, http.MethodPost, TimerPath, timer); code != http.StatusOK {
		t.Fatalf("a timer: %d %s", code, body)
	}
	if tm, ok := k.rows.Timer("acme", "round"); !ok || tm.Every.Minutes() != 1 {
		t.Errorf("acme's round timer is %+v (%v), want every minute", tm, ok)
	}
	for _, r := range []struct {
		what, path, body string
		status           int
	}{
		{"a row of a fleet not owned", QueueRowPath, strings.Replace(row, `"acme"`, `"tidy"`, 1), http.StatusNotFound},
		{"a read of a fleet not owned", QueueOpenPath, `{"contract":` + c + `,"project":"tidy"}`, http.StatusNotFound},
		{"a timer of a fleet not owned", TimerPath, strings.Replace(timer, `"acme"`, `"tidy"`, 1), http.StatusNotFound},
		{"a row of another contract", QueueRowPath, strings.Replace(row, `"contract":`+c, `"contract":`+strconv.Itoa(spec.ContractVersion+1), 1), http.StatusConflict},
	} {
		if code, body := call(t, h, http.MethodPost, r.path, r.body); code != r.status {
			t.Errorf("%s: %d %s, want %d", r.what, code, body, r.status)
		}
	}
	if got, _ := k.rows.Queued(t.Context(), "acme"); len(got) != 1 {
		t.Errorf("after the refusals acme holds %d open rows, want its one", len(got))
	}
}
