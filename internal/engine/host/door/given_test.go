package door

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Host's given copies go to the fleet's one writer through the door and
// come back, a kind the fleet holds no row of null, even where the rows
// give it as an empty list; a put that is not whole, or names no machine,
// is refused and writes nothing, and a fleet not owned is refused both ways.
//
// What it costs when this fails: the Engine keeps a copy no Host could
// read, or a guard reads a kind as given none when nothing was given.
func TestTheDoorKeepsWhatAHostWasGiven(t *testing.T) {
	t.Parallel()
	k := &keeper{rows: fleetRows{emptyKinds: true}}
	h := Handler(k)
	put := `{"contract":` + strconv.Itoa(spec.ContractVersion) + `,"project":"acme","machine":"box","limits":[{"name":"cap","amount":4,"at":"2026-12-07T09:00:00Z"}],"leases":[]}`
	if code, body := call(t, h, http.MethodPost, GivenPath, put); code != http.StatusOK {
		t.Fatalf("a whole put: %d %s", code, body)
	}
	code, body := call(t, h, http.MethodGet, GivenPath+"?fleet=acme", "")
	var m spec.EngineGiven
	if err := json.Unmarshal([]byte(body), &m); code != http.StatusOK || err != nil {
		t.Fatalf("the read: %d %s (%v)", code, body, err)
	}
	if len(m.Limits) != 1 || m.Limits[0].Name != "cap" || m.Limits[0].Amount != 4 || m.Project != "acme" {
		t.Errorf("the read holds %+v, want acme's one limit", m)
	}
	for _, kind := range []string{`"config":null`, `"leases":null`, `"approvals":null`, `"scopes":null`} {
		if !strings.Contains(body, kind) {
			t.Errorf("the read %s says no %s: a kind with no rows is unread", body, kind)
		}
	}
	notWhole := `{"contract":` + strconv.Itoa(spec.ContractVersion) + `,"project":"acme","machine":"box","limits":[{"name":"cap","amount":-1,"at":"2026-12-07T09:00:00Z"}]}`
	if code, body := call(t, h, http.MethodPost, GivenPath, notWhole); code != http.StatusBadRequest {
		t.Errorf("a limit below 0: %d %s, want 400", code, body)
	}
	if code, body := call(t, h, http.MethodPost, GivenPath, strings.Replace(put, `"machine":"box",`, "", 1)); code != http.StatusBadRequest {
		t.Errorf("a put that names no machine: %d %s, want 400", code, body)
	}
	if got, _ := k.rows.LastGiven(t.Context(), "acme"); len(got.Limits) != 1 || got.Limits[0].Amount != 4 {
		t.Errorf("after the refused puts acme holds %+v, want its limit of 4", got.Limits)
	}
	other := strings.Replace(put, `"acme"`, `"tidy"`, 1)
	if code, body := call(t, h, http.MethodPost, GivenPath, other); code != http.StatusNotFound {
		t.Errorf("a put to a fleet not owned: %d %s, want 404", code, body)
	}
	if code, body := call(t, h, http.MethodGet, GivenPath+"?fleet=tidy", ""); code != http.StatusNotFound {
		t.Errorf("a read of a fleet not owned: %d %s, want 404", code, body)
	}
}
