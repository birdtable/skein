package door

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ledgerCall is h's answer to the ledger's read of query: its status, its
// body and its end trailer.
func ledgerCall(t *testing.T, h http.Handler, query string) (int, string, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine"+LedgerPath+"?"+query, http.NoBody))
	res := w.Result()
	defer func() { _ = res.Body.Close() }()
	return w.Code, w.Body.String(), res.Trailer.Get(spec.EngineLedgerEnd)
}

// The ledger's read answers an owned fleet's chain, one machine's where the
// query names one, and says it ended whole in its trailer; a fleet not
// owned is refused before any line, and an answer cut short after a line
// has no such trailer.
//
// What it costs when this fails: skein verify reads a chain cut short as
// a whole one, or reads a fleet the engine does not keep.
func TestTheLedgersReadSaysWhenItEndedWhole(t *testing.T) {
	t.Parallel()
	k := &keeper{rows: fleetRows{ledger: []string{"box 1", "box 2", "box-2 1"}}}
	h := Handler(k)
	for query, want := range map[string]string{"fleet=acme": "box 1\nbox 2\nbox-2 1\n", "fleet=acme&machine=box-2": "box-2 1\n"} {
		if code, body, end := ledgerCall(t, h, query); code != http.StatusOK || body != want || end != spec.EngineLedgerWhole {
			t.Errorf("%s: %d %q, end %q; want 200 %q, end %q", query, code, body, end, want, spec.EngineLedgerWhole)
		}
	}
	if code, body, end := ledgerCall(t, h, "fleet=tidy"); code != http.StatusNotFound || end != "" {
		t.Errorf("a fleet not owned: %d %q, end %q; want 404 and no end", code, body, end)
	}
	k.rows.fault, k.rows.faultAfter = errors.New("the database is gone"), 0
	if code, body, end := ledgerCall(t, h, "fleet=acme"); code != http.StatusInternalServerError || end != "" {
		t.Errorf("a fault before any line: %d %q, end %q; want 500 and no end", code, body, end)
	}
	k.rows.faultAfter = 1
	if code, body, end := ledgerCall(t, h, "fleet=acme"); code != http.StatusOK || body != "box 1\n" || end != "" {
		t.Errorf("a fault after a line: %d %q, end %q; want the line and no end", code, body, end)
	}
}
