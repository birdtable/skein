package forgelimit

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A limit is held until its time and no longer, each resource apart; a time
// further off than the forge's hour is cut to it, and a mark that does not
// read holds nothing.
//
// What it costs when this fails: one wrong header stops every call to the
// forge for days, or a limit named is asked past.
func TestALimitIsHeldUntilItsTime(t *testing.T) {
	t.Parallel()
	state, now := isolate.TempDir(t), time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	hold := func(resource string, until time.Time) {
		t.Helper()
		if err := Hold(state, resource, now, until); err != nil {
			t.Fatal(err)
		}
	}
	hold(Core, now.Add(10*time.Minute))
	if at, held := Until(state, Core, now); !held || !at.Equal(now.Add(10*time.Minute)) {
		t.Errorf("held %v until %s", held, at)
	}
	if _, held := Until(state, GraphQL, now); held {
		t.Error("the plain calls' limit holds the queries")
	}
	if got := Line(state, now); !strings.Contains(got, "03:17:00Z") {
		t.Errorf("said as %q", got)
	}
	if _, held := Until(state, Core, now.Add(10*time.Minute)); held || Line(state, now.Add(10*time.Minute)) != "" {
		t.Error("still held at its reset")
	}
	hold(GraphQL, now.Add(72*time.Hour))
	if at, held := Until(state, GraphQL, now); !held || !at.Equal(now.Add(Longest)) {
		t.Errorf("a reset three days off holds until %s", at)
	}
	if err := os.WriteFile(file(state, Core), []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, held := Until(state, Core, now); held {
		t.Error("a mark that does not read holds")
	}
	for _, bad := range []string{"", "../core", "Core"} {
		if Hold(state, bad, now, now) == nil {
			t.Errorf("resource %q was kept", bad)
		}
	}
}
