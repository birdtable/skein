package door

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldStart keeps q in place of the row of its agent, refusing one that
// waits for nothing the record knows, as the store does.
func (r *fleetRows) HoldStart(_ context.Context, q spec.HostQueued) error {
	if q.WaitsFor != spec.WaitsForPlace && q.WaitsFor != spec.WaitsForMemory && q.WaitsFor != spec.WaitsForLogin {
		return fmt.Errorf("%w: waits for %q", spec.ErrRefusedRow, q.WaitsFor)
	}
	r.held = slices.DeleteFunc(r.held, func(h spec.HostQueued) bool { return h.Agent == q.Agent && h.Machine == q.Machine })
	r.held = append(r.held, q)
	return nil
}

// HeldStarts are the starts held on machine, in the order written.
func (r *fleetRows) HeldStarts(_ context.Context, _, machine string) ([]spec.HostQueued, error) {
	var out []spec.HostQueued
	for _, h := range r.held {
		if h.Machine == machine {
			out = append(out, h)
		}
	}
	return out, nil
}

// DropStart removes the one start held.
func (r *fleetRows) DropStart(_ context.Context, _, machine, agent string) error {
	r.held = slices.DeleteFunc(r.held, func(h spec.HostQueued) bool { return h.Agent == agent && h.Machine == machine })
	return nil
}

// HoldQueued says so.
func (r *fleetRows) HoldQueued(_ context.Context, _, agent, machine string) error {
	r.said = append(r.said, "held "+agent+" on "+machine)
	return nil
}

// DoneQueued says so.
func (r *fleetRows) DoneQueued(_ context.Context, _, agent string) error {
	r.said = append(r.said, "done "+agent)
	return nil
}

// The starts a Host holds reach the writer of the fleet each call names: a
// start held, read back on its machine alone and the oldest first, dropped;
// its queue row held on the machine and then done. Each write answers done
// with the contract version; a row the record refuses is 400 and a fleet
// not owned 404, each writing nothing.
//
// What it costs when this fails: a start the Host holds is lost at the
// door, read on another machine, or never ends in the Orchestrator's queue.
func TestTheHeldStartsReachTheFleetsWriter(t *testing.T) {
	t.Parallel()
	c := spec.ContractVersion
	k := &keeper{}
	h := Handler(k)
	done := fmt.Sprintf(`{"contract":%d}`, c)
	post := func(path, body string) (int, string) {
		t.Helper()
		code, out := call(t, h, http.MethodPost, path, fmt.Sprintf(`{"contract":%d,`, c)+body)
		return code, strings.TrimSpace(out)
	}
	for _, body := range []string{
		`"project":"acme","machine":"box","agent":"builder-2","waits_for":"place","reason":"4 of 4 places","since":"2026-12-07T06:00:00Z"}`,
		`"project":"acme","machine":"box","agent":"hub","waits_for":"login","reason":"no login","since":"2026-12-07T06:01:00Z"}`,
		`"project":"acme","machine":"other","agent":"tidy","waits_for":"memory","reason":"2 GB","since":"2026-12-07T06:02:00Z"}`,
	} {
		if code, out := post(spec.EngineHoldStartPath, body); code != http.StatusOK || out != done {
			t.Fatalf("hold: %d %s", code, out)
		}
	}
	held := func() []string {
		t.Helper()
		code, out := post(spec.EngineHeldStartsPath, `"project":"acme","machine":"box"}`)
		var m spec.EngineHeld
		if err := json.Unmarshal([]byte(out), &m); code != http.StatusOK || err != nil || m.Contract != c {
			t.Fatalf("held: %d %s (%v)", code, out, err)
		}
		var got []string
		for _, s := range m.Starts {
			got = append(got, s.Agent+" "+s.WaitsFor+" "+s.Reason+" "+s.Since.Format("15:04"))
		}
		return got
	}
	if got := held(); !slices.Equal(got, []string{"builder-2 place 4 of 4 places 06:00", "hub login no login 06:01"}) {
		t.Errorf("held on box: %v", got)
	}
	if code, out := post(spec.EngineDropStartPath, `"project":"acme","machine":"box","agent":"builder-2"}`); code != http.StatusOK || out != done {
		t.Fatalf("drop: %d %s", code, out)
	}
	if got := held(); !slices.Equal(got, []string{"hub login no login 06:01"}) {
		t.Errorf("held on box after the drop: %v", got)
	}
	for path, body := range map[string]string{
		spec.EngineHoldQueuedPath: `"project":"acme","agent":"hub","machine":"box"}`,
		spec.EngineDoneQueuedPath: `"project":"acme","agent":"hub"}`,
	} {
		if code, out := post(path, body); code != http.StatusOK || out != done {
			t.Fatalf("%s: %d %s", path, code, out)
		}
	}
	if !slices.Contains(k.rows.said, "held hub on box") || !slices.Contains(k.rows.said, "done hub") {
		t.Errorf("the queue rows said %v", k.rows.said)
	}

	before := len(k.rows.held)
	if code, _ := post(spec.EngineHoldStartPath, `"project":"acme","machine":"box","agent":"x","waits_for":"luck","reason":"r","since":"2026-12-07T06:00:00Z"}`); code != http.StatusBadRequest {
		t.Errorf("a start that waits for nothing the record knows: %d, want 400", code)
	}
	if code, _ := post(spec.EngineHoldStartPath, `"project":"tidy","machine":"box","agent":"x","waits_for":"place","reason":"r","since":"2026-12-07T06:00:00Z"}`); code != http.StatusNotFound {
		t.Errorf("a fleet not owned: %d, want 404", code)
	}
	if code, _ := post(spec.EngineHeldStartsPath, `"project":"tidy","machine":"box"}`); code != http.StatusNotFound {
		t.Errorf("a read of a fleet not owned: %d, want 404", code)
	}
	if len(k.rows.held) != before {
		t.Errorf("a refused hold was written: %v", k.rows.held)
	}
}
