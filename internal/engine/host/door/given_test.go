package door

import (
	"encoding/json"
	"fmt"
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
	put := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","limits":[{"name":"cap","amount":4,"at":"2026-12-07T09:00:00Z"}],"leases":[]}`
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
	notWhole := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","limits":[{"name":"cap","amount":-1,"at":"2026-12-07T09:00:00Z"}]}`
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

// A given put carries every agent's whole effective config, 4 to 6 KB each and
// 70 KB and more where a deny list is long, so /given takes a body up to
// givenMax: a fleet of 50 agents at 80 KB is
// kept whole, and a body past givenMax is refused. Every other write keeps
// maxBody: a 65 KiB own is still refused.
//
// What it costs when this fails: every round's put of a fleet past about a
// dozen agents is refused at maxBody, as it was from 7 Dec, and the Engine
// keeps no fleet's configs; or a route meant for a name and a path takes a
// megabyte.
func TestAGivenPutOfAWholeFleetIsTakenAndOtherWritesKeepTheirCap(t *testing.T) {
	t.Parallel()
	k := &keeper{rows: fleetRows{}}
	h := Handler(k)
	put := func(agents, size int) string {
		rows := make([]string, agents)
		for i := range rows {
			rows[i] = fmt.Sprintf(`{"agent":"builder-%d","version":"v1","effective":{"summary":%q},"at":"2026-12-10T19:00:00Z"}`, i, strings.Repeat("a", size))
		}
		return `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","config":[` + strings.Join(rows, ",") + `]}`
	}
	fleet := put(50, 80_000)
	if code, body := call(t, h, http.MethodPost, GivenPath, fleet); code != http.StatusOK {
		t.Fatalf("a put of 50 agents' configs, %d bytes: %d %s", len(fleet), code, body)
	}
	if got, err := k.rows.LastGiven(t.Context(), "acme"); err != nil || len(got.Config) != 50 {
		t.Errorf("acme holds %d configs (%v), want 50", len(got.Config), err)
	}
	past := put(1, givenMax)
	if code, body := call(t, h, http.MethodPost, GivenPath, past); code != http.StatusBadRequest || !strings.Contains(body, "too large") {
		t.Errorf("a put of %d bytes, past givenMax: %d %s, want 400, too large", len(past), code, body)
	}
	own := fmt.Sprintf(`{"contract":%d,"name":"acme","file":"/w/%s.toml"}`, spec.DoorVersion, strings.Repeat("a", 65<<10))
	if code, body := call(t, h, http.MethodPost, OwnPath, own); code != http.StatusBadRequest || !strings.Contains(body, "too large") {
		t.Errorf("an own of %d bytes, past maxBody: %d %s, want 400, too large", len(own), code, body)
	}
}
