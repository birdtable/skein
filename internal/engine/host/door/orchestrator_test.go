package door

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutOrchestrator keeps o, refusing a place the record does not know as the
// store does.
func (r *fleetRows) PutOrchestrator(_ context.Context, o spec.Orchestrator) error {
	if o.Place != spec.PlaceMachine && o.Place != spec.PlaceServer {
		return fmt.Errorf("%w: place %q", spec.ErrRefusedRow, o.Place)
	}
	r.orch = append(r.orch, o)
	return nil
}

// The place that orchestrates a fleet reaches the writer of the fleet the
// message names, as the row sent, a machine and a hand-over left out read
// as none, and the committed write answers done with the contract version.
// A fleet the engine does not own answers 404, and a row the record
// refuses 400, each writing nothing; a request of another contract is
// refused before the keeper is reached.
//
// What it costs when this fails: a fleet's Orchestrator is never recorded,
// or is recorded into a fleet this engine does not own.
func TestTheOrchestratorReachesTheFleetsWriter(t *testing.T) {
	t.Parallel()
	c := spec.ContractVersion
	k := &keeper{}
	h := Handler(k)
	put := fmt.Sprintf(`{"contract":%d,"project":"acme","place":"machine","machine":"box","since":"2026-12-07T06:00:00Z","protocol":1}`, c)
	if code, body := call(t, h, http.MethodPost, OrchestratorPath, put); code != http.StatusOK || strings.TrimSpace(body) != fmt.Sprintf(`{"contract":%d}`, c) {
		t.Fatalf("put: %d %s", code, body)
	}
	want := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box",
		Since: time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC), Protocol: 1}
	if len(k.rows.orch) != 1 || k.rows.orch[0] != want {
		t.Errorf("the rows recorded are %+v, want only %+v", k.rows.orch, want)
	}

	for name, tc := range map[string]struct {
		body    string
		status  int
		says    string
		reached bool
	}{
		"a fleet not owned": {fmt.Sprintf(`{"contract":%d,"project":"tidy","place":"machine","machine":"box","since":"2026-12-07T06:00:00Z","protocol":1}`, c),
			http.StatusNotFound, `"tidy" is not owned`, true},
		"a place the record does not know": {fmt.Sprintf(`{"contract":%d,"project":"acme","place":"cloud","since":"2026-12-07T06:00:00Z","protocol":1}`, c),
			http.StatusBadRequest, spec.ErrRefusedRow.Error(), true},
		"another contract": {fmt.Sprintf(`{"contract":%d,"project":"acme","place":"machine","since":"2026-12-07T06:00:00Z","protocol":1}`, c+1),
			http.StatusConflict, reasons.ContractMismatch(strconv.Itoa(c+1), strconv.Itoa(c)), false},
		"a field the message has not": {fmt.Sprintf(`{"contract":%d,"project":"acme","place":"machine","term":2}`, c),
			http.StatusBadRequest, `unknown field "term"`, false},
	} {
		k := &keeper{}
		code, body := call(t, Handler(k), http.MethodPost, OrchestratorPath, tc.body)
		if code != tc.status || (k.calls > 0) != tc.reached || len(k.rows.orch) != 0 {
			t.Errorf("%s: %d %s, the keeper reached %d times and %d rows recorded; want %d and none", name, code, body, k.calls, len(k.rows.orch), tc.status)
			continue
		}
		var r spec.EngineRefusal
		if err := json.Unmarshal([]byte(body), &r); err != nil || r.Contract != c || !strings.Contains(r.Error, tc.says) {
			t.Errorf("%s: %s (%v), want contract %d and %q", name, body, err, c, tc.says)
		}
	}
	if code, _ := call(t, h, http.MethodGet, OrchestratorPath, ""); code != http.StatusMethodNotAllowed {
		t.Errorf("a GET of the orchestrator: %d, want %d", code, http.StatusMethodNotAllowed)
	}
}
