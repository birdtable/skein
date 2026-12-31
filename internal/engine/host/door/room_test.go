package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func (k *keeper) Room() (spec.MachineRoom, error) { return &k.rows, nil }

func (k *keeper) Keeping() []spec.Keeping                { return nil }
func (k *keeper) Jobs() spec.EngineJobs                  { return spec.EngineJobs{Contract: spec.DoorVersion} }
func (k *keeper) ProjectRows() (spec.ProjectRows, error) { return &k.rows, nil }

func (k *keeper) OwnRun(context.Context) (spec.EngineOwnRun, error) {
	return spec.EngineOwnRun{Contract: spec.DoorVersion}, nil
}

func (k *keeper) JobHistory() (spec.JobHistory, error) { return &k.rows, nil }

// roomless is a keeper whose engine opened no machine's database.
type roomless struct{ keeper }

func (*roomless) Room() (spec.MachineRoom, error) {
	return nil, errors.New("no machine's database open")
}

// What the machine's agents and jobs hold reaches the machine's room with
// no fleet owned: a holding kept, read back on its machine alone, released.
// Each write answers done with the contract version, a holding the record
// refuses, or a job slot's, which the engine alone writes, is 400; a job
// slot's row is read whole; and an engine with no machine's database 500, keeping
// nothing.
//
// What it costs when this fails: a Host's holdings are lost at the door, so
// it counts room its agents no longer hold, or none they do.
func TestTheRoomReachesTheMachinesDatabase(t *testing.T) {
	t.Parallel()
	c := spec.DoorVersion
	k := &keeper{}
	h := Handler(k)
	post := func(h http.Handler, path, body string) (int, string) {
		t.Helper()
		code, out := call(t, h, http.MethodPost, path, fmt.Sprintf(`{"contract":%d,`, c)+body)
		return code, strings.TrimSpace(out)
	}
	done := fmt.Sprintf(`{"contract":%d}`, c)
	for _, body := range []string{
		`"machine":"box","resource":"memory","holder":"builder-2","project":"acme","amount":681574400,"since":"2026-12-07T03:00:00Z"}`,
		`"machine":"box","resource":"login","holder":"hub","amount":1,"since":"2026-12-07T02:59:00Z"}`,
		`"machine":"other","resource":"login","holder":"hub","amount":1,"since":"2026-12-07T03:00:00Z"}`,
	} {
		if code, out := post(h, spec.EngineHoldRoomPath, body); code != http.StatusOK || out != done {
			t.Fatalf("hold: %d %s", code, out)
		}
	}
	held := func() []string {
		t.Helper()
		code, out := post(h, spec.EngineRoomHeldPath, `"machine":"box"}`)
		var m spec.EngineRoom
		if err := json.Unmarshal([]byte(out), &m); code != http.StatusOK || err != nil || m.Contract != c {
			t.Fatalf("held: %d %s (%v)", code, out, err)
		}
		var got []string
		for _, r := range m.Holdings {
			got = append(got, fmt.Sprintf("%s %s %s %d %s", r.Resource, r.Holder, r.Project, r.Amount, r.Since.Format("15:04")))
		}
		return got
	}
	if got := strings.Join(held(), "; "); got != "login hub  1 02:59; memory builder-2 acme 681574400 03:00" {
		t.Errorf("box holds %s", got)
	}
	if code, out := post(h, spec.EngineReleaseRoomPath, `"machine":"box","resource":"login","holder":"hub"}`); code != http.StatusOK || out != done {
		t.Fatalf("release: %d %s", code, out)
	}
	if got := strings.Join(held(), "; "); got != "memory builder-2 acme 681574400 03:00" {
		t.Errorf("box holds %s after the release", got)
	}
	if code, _ := post(h, spec.EngineHoldRoomPath, `"machine":"box","resource":"disk","holder":"x","amount":1,"since":"2026-12-07T03:00:00Z"}`); code != http.StatusBadRequest {
		t.Errorf("a holding of disk: %d, want 400", code)
	}
	if code, _ := post(h, spec.EngineHoldRoomPath, `"machine":"box","resource":"job_slot","holder":"check","amount":1,"since":"2026-12-07T03:00:00Z","slot":{"queue":"check","number":-1}}`); code != http.StatusBadRequest {
		t.Errorf("a job slot held through the door: %d, want 400", code)
	}
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	slot := spec.RoomHolding{Machine: "slots", Resource: spec.RoomJobSlot, Holder: "check/1", Project: "acme", Amount: 1, Since: at,
		Slot: spec.RoomSlot{Queue: "check", Number: 1, Job: "race", Agent: "hub", Kind: "hub", Priority: 5, PID: 41, Command: "go test"}}
	queue := spec.RoomHolding{Machine: "slots", Resource: spec.RoomJobSlot, Holder: "other", Since: at,
		Slot: spec.RoomSlot{Queue: "other", Number: spec.SlotWaits, ReadSince: at.Add(time.Minute), Unread: "denied"}}
	if err := k.rows.ShowSlots(t.Context(), "slots", []spec.RoomHolding{slot, queue}); err != nil {
		t.Fatal(err)
	}
	code, out := post(h, spec.EngineRoomHeldPath, `"machine":"slots"}`)
	var m spec.EngineRoom
	if err := json.Unmarshal([]byte(out), &m); code != http.StatusOK || err != nil || len(m.Holdings) != 2 ||
		m.Holdings[0].Row() != slot || m.Holdings[1].Row() != queue {
		t.Errorf("the job slots crossed the door as %d %s (%v), want %+v and %+v", code, out, err, slot, queue)
	}
	if code, _ := post(Handler(&roomless{}), spec.EngineHoldRoomPath, `"machine":"box","resource":"login","holder":"x","amount":1,"since":"2026-12-07T03:00:00Z"}`); code != http.StatusInternalServerError {
		t.Errorf("an engine with no machine's database: %d, want 500", code)
	}
	if got := len(held()); got != 1 {
		t.Errorf("box holds %d after the refusals, want 1", got)
	}
}
