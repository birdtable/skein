package view

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
)

// Every route of the contract is bounded: one that takes a window answers a
// window as long as its cap and refuses one a minute longer, one that takes a
// page answers a page as full as its limit and refuses one item more, each
// with 400 and the Error's code; and every route is in api.Bounds, with why
// when it takes neither. The fixture keeps transcripts 30 days, so the window
// cap here is api.MinWindowDays.
//
// What it costs when this fails: a route answers any window it is asked for,
// and one request reads every transcript on the machine, or a refusal does
// not say which bound it was past.
func TestEveryRouteIsBounded(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	h := fixtureServer(t, nil)
	to := time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)
	routes := []string{api.RouteHealth, api.RouteProjects, api.RouteRegistry, api.RouteSnapshot, api.RouteAgent, api.RouteHistory,
		api.RouteRelations, api.RouteActivity, api.RouteTimeline, api.RouteSamples, api.RouteCapacity, api.RouteEvents}
	bounds := map[string]api.Bound{}
	for _, b := range api.Bounds() {
		bounds[b.Route] = b
	}
	for _, r := range routes {
		b, ok := bounds[r]
		switch {
		case !ok:
			t.Errorf("%s is not in api.Bounds: its window cap and page limit are unsaid", r)
		case b.Window == "" && b.Page == "" && b.None == "":
			t.Errorf("%s takes no window and no page, and api.Bounds does not say why", r)
		}
	}
	path := func(route string, q url.Values) string {
		p := strings.NewReplacer("{project}", "acme", "{agent}", "hub").Replace(route)
		if route == api.RouteRelations {
			q.Set("agent", "hub")
		}
		return p + "?" + q.Encode()
	}
	ask := func(route string, q url.Values, code string) {
		t.Helper()
		rec := get(t, h, path(route, q))
		var e api.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if code == "" {
			if rec.Code != http.StatusOK {
				t.Errorf("%s at its bound: %d %s, want 200", path(route, q), rec.Code, e.Error)
			}
			return
		}
		if rec.Code != http.StatusBadRequest || e.Code != code {
			t.Errorf("%s past its bound: %d, code %q, want 400 and %q: the route has no cap", path(route, q), rec.Code, e.Code, code)
		}
	}
	window := func(d time.Duration) url.Values {
		return url.Values{"from": {to.Add(-d).Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
	}
	days := time.Duration(api.MinWindowDays) * 24 * time.Hour
	for _, r := range routes {
		b := bounds[r]
		if b.Window != "" {
			ask(r, window(days), "")
			ask(r, window(days+time.Minute), api.CodeWindowCap)
		}
		if b.Page != "" && r == api.RouteHistory {
			q := window(api.MaxBuckets * time.Minute)
			q.Set("bucket", "minute")
			ask(r, q, "")
			q = window((api.MaxBuckets + 1) * time.Minute)
			q.Set("bucket", "minute")
			ask(r, q, api.CodePageLimit)
		} else if b.Page != "" {
			t.Errorf("%s has a page limit the test does not ask past", r)
		}
	}
}
