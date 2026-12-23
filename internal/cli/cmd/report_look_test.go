package cmd

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// A report with no --since starts where the person last looked at the fleet
// in the app. A --since given wins, nobody having looked is 18:00, and a look
// that can't be read is 18:00 and said (R5).
//
// What it costs when this fails: what failed while the person was away is
// left out of the report, or a night is reported as theirs that they saw.
func TestTheReportStartsWhereYouLastLooked(t *testing.T) { //nolint:paralleltest // swaps EngineKept and the report's clock
	now := time.Now()
	fleetAt(t, now)
	swap(t, &reportNow, func() time.Time { return now })
	kept := &contract.Kept{}
	swap(t, &EngineKept, func(string) spec.EngineKept { return kept })
	evening, err := ParseSince("18:00", now)
	if err != nil {
		t.Fatal(err)
	}
	report := func(since string, want time.Time, unread bool) {
		t.Helper()
		out, code := capture(t, func() int {
			return MorningReport(envDirs(t), ReportOptions{File: "../../app/rostertree/testdata/acme.toml", Since: since, JSON: true})
		})
		var r struct {
			Since  time.Time `json:"since"`
			Unread []string  `json:"unread"`
		}
		if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil {
			t.Fatalf("exit %d %v\n%s", code, err, out)
		}
		if !r.Since.Equal(want) {
			t.Errorf("--since %q starts at %v, want %v", since, r.Since, want)
		}
		if said := strings.Contains(strings.Join(r.Unread, "\n"), "last looked in the app"); said != unread {
			t.Errorf("--since %q: the look said unread %v, want %v: %q", since, said, unread, r.Unread)
		}
	}
	report("", evening, false)
	looked := now.Add(-3 * time.Hour).Truncate(time.Second)
	if err := kept.PutAppLook(t.Context(), "acme", looked); err != nil {
		t.Fatal(err)
	}
	report("", looked, false)
	report("12h", now.Add(-12*time.Hour), false)
	if err := kept.PutAppLook(t.Context(), "acme", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	report("", evening, true)
	kept.Down = spec.ErrEngineDown
	report("", evening, true)
}
