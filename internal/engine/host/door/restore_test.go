package door

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restorer is a Keeper that only restores, its asks recorded.
type restorer struct {
	Keeper
	asked []string
}

func (r *restorer) Restore(_ context.Context, name, backup string) (string, error) {
	r.asked = append(r.asked, name+" "+backup)
	return "/state/replaced", nil
}

// The restore takes an absolute, clean path and answers where the replaced
// database is.
//
// What it costs when this fails: a file named relative to wherever the
// engine runs is put in a database's place.
func TestTheRestoreRouteTakesAWholePath(t *testing.T) {
	t.Parallel()
	k := &restorer{}
	mux := http.NewServeMux()
	restoreRoute(mux, k)
	post := func(backup string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body := `{"contract":` + strconv.Itoa(spec.ContractVersion) + `,"name":"acme","backup":` + strconv.Quote(backup) + `}`
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, spec.EngineRestorePath, strings.NewReader(body)))
		return w
	}
	for _, bad := range []string{"b/new", "/b/../new", ""} {
		if w := post(bad); w.Code != http.StatusBadRequest || len(k.asked) != 0 {
			t.Errorf("%q: %d, asked %v", bad, w.Code, k.asked)
		}
	}
	if w := post("/b/new"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/state/replaced") || len(k.asked) != 1 {
		t.Errorf("a whole path: %d %s, asked %v", w.Code, w.Body, k.asked)
	}
}
