package read_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// scopedUsage is cswap's usage table with model-scoped weekly windows:
// alex's plan-a week at 97% beside an all-models week at 10%, and a
// plan-b week whose share was not read; sam's reading holds none; kim's
// scoped list is an object, which does not read.
const scopedUsage = `{"schemaVersion": 2, "accounts": {
  "1": {"email": "alex@example.com", "fetchedAt": 1792573200.5,
        "lastGood": {"five_hour": {"pct": 10.0, "resets_at": "2026-10-21T15:00:00+00:00"},
                     "seven_day": {"pct": 10.0, "resets_at": "2026-10-24T08:00:00+00:00"},
                     "scoped": [{"name": "plan-a", "pct": 97.0, "resets_at": "2026-10-23T08:00:00+00:00"},
                                {"name": "plan-b", "resets_at": "2026-10-23T08:00:00+00:00"}]}},
  "2": {"email": "sam@example.com", "fetchedAt": 1792573200.5,
        "lastGood": {"five_hour": {"pct": 12.0, "resets_at": "2026-10-21T15:00:00+00:00"},
                     "seven_day": {"pct": 20.0, "resets_at": "2026-10-24T08:00:00+00:00"}}},
  "3": {"email": "kim@example.com", "fetchedAt": 1792573200.5,
        "lastGood": {"five_hour": {"pct": 5.0, "resets_at": "2026-10-21T15:00:00+00:00"},
                     "seven_day": {"pct": 30.0, "resets_at": "2026-10-24T08:00:00+00:00"},
                     "scoped": {"name": "plan-a", "pct": 50.0}}}
}}`

// TestTheViewSaysTheScopedWindow is #3383's gate: the view's account
// reading names each model-scoped weekly window by the switcher's name,
// with its own share and reset, apart from the week every model shares; a
// window whose share was not read is null, never 0; an account with none
// has [] and never null; a list that does not read says why, the
// account's other windows still read (R5); and binds is null on every
// account, since no rule says which window binds (#3386).
//
// What it costs when this fails: the page shows an account with room
// while its model's week is spent, or a share it never read as 0.
func TestTheViewSaysTheScopedWindow(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	dir := isolate.TempDir(t)
	if err := readtest.Copy(cfg.CswapDir, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(scopedUsage), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.CswapDir = dir
	h, err := read.New(cfg).Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]api.Account{}
	for _, a := range h.Accounts {
		by[a.Name] = a
	}
	// the view names an account by its alias, or its number: never an email
	alex, sam, kim := by["account-1"], by["work"], by["account-3"]

	reset := time.Date(2026, 10, 23, 8, 0, 0, 0, time.UTC)
	if len(alex.Scoped) != 2 || alex.ScopedUnread != nil {
		t.Fatalf("alex's scoped windows: %+v (%v), want plan-a and plan-b", alex.Scoped, alex.ScopedUnread)
	}
	if a := alex.Scoped[0]; a.Name != "plan-a" || a.Pct == nil || *a.Pct != 97 || a.Reset == nil || !a.Reset.Equal(reset) {
		t.Errorf("plan-a: %+v, want 97%% resetting %v", a, reset)
	}
	if alex.WeekPct == nil || *alex.WeekPct != 10 {
		t.Errorf("alex's all-models week: %v, want its own 10%%", alex.WeekPct)
	}
	if b := alex.Scoped[1]; b.Name != "plan-b" || b.Pct != nil || b.Reset == nil {
		t.Errorf("plan-b, its share not read: %+v, want its share null", b)
	}
	if sam.Scoped == nil || len(sam.Scoped) != 0 || sam.ScopedUnread != nil {
		t.Errorf("sam, no scoped windows: %+v (%v), want [] and no reason", sam.Scoped, sam.ScopedUnread)
	}
	if len(kim.Scoped) != 0 || kim.ScopedUnread == nil || !strings.Contains(*kim.ScopedUnread, "not a list") || kim.WeekPct == nil {
		t.Errorf("kim, a list that does not read: %+v (%v), want why and the week still read", kim.Scoped, kim.ScopedUnread)
	}

	for _, a := range h.Accounts {
		if a.Binds != nil {
			t.Errorf("%s binds %q: no rule says which window binds until #3386, so binds is null", a.Name, *a.Binds)
		}
	}

	b, err := json.Marshal(h.Accounts)
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, want := range []string{`"scoped":[]`, `{"name":"plan-b","pct":null,`, `"scopedUnread":null`, `"binds":null`} {
		if !strings.Contains(js, want) {
			t.Errorf("the accounts as the page reads them hold no %s:\n%s", want, js)
		}
	}
}
