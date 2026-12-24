package nowline_test

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// While GitHub's limit is used up, the words say until when and how many of
// this fleet's lines wait, another fleet's left out; past the reset they are
// gone, whatever still waits.
//
// What it costs when this fails: a person sees a run log that stands still,
// and not that its lines are safe on the machine and when they go.
func TestTheUsedUpLimitSaysHowManyLinesWait(t *testing.T) {
	t.Parallel()
	state, now := isolate.TempDir(t), time.Now()
	says := func(at time.Time, want string, waits bool) {
		t.Helper()
		got, w := nowline.LimitSaid(state, "acme", at)
		if w != waits || want == "" && got != "" || !strings.HasSuffix(got, want) {
			t.Errorf("said %q, waits %v; want it to end %q, %v", got, w, want, waits)
		}
	}
	hold := func(project, text string) {
		t.Helper()
		r := nowline.Keeping(nowline.Runs{Repo: "acme/hq", Folder: "docs/runs"}, state, project)
		if _, err := nowline.Hold(r, nowline.Ask{Who: "hub", Text: text, At: now}, "GitHub refuses"); err != nil {
			t.Fatal(err)
		}
	}
	hold("acme", "one")
	says(now, "", false)
	if err := forgelimit.Hold(state, forgelimit.Core, now, now.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	until := now.Add(20 * time.Minute).UTC().Format("15:04:05Z")
	hold("shop", "another fleet's")
	says(now, until+"; 1 run-log line waits here and is written after that", true)
	hold("acme", "two")
	says(now, until+"; 2 run-log lines wait here and are written after that", true)
	if got, waits := nowline.LimitSaid(state, "empty", now); waits || !strings.HasSuffix(got, until) {
		t.Errorf("a fleet with no line waiting says %q, %v", got, waits)
	}
	says(now.Add(21*time.Minute), "", false)
}
