package host

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// probe is a launchd that answers State with err, and nothing loaded.
type probe struct {
	spec.Service
	err error
}

func (p probe) State(context.Context, string) (spec.ServiceJob, error) {
	return spec.ServiceJob{}, p.err
}

// #3606: a host whose user lookup and launchd answer has no fault; one that
// fails either is named, each in one line that says what still works and
// that a reboot clears it; a reader not handed in is not read.
//
// What it costs when this fails: every control fails at once with no common
// cause named, and each seat diagnoses it alone, as on 30 Nov and 2 Dec.
func TestFaultsNameTheUserLookupAndLaunchd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ok := func(int) string { return "" }
	if got := Faults(ctx, 501, ok, probe{}); len(got) != 0 {
		t.Errorf("a healthy host: %q", got)
	}
	if got := Faults(ctx, 501, nil, nil); len(got) != 0 {
		t.Errorf("nothing read: %q", got)
	}
	var asked int
	broken := func(uid int) string { asked = uid; return "user: lookup userid 501: error 141" }
	got := Faults(ctx, 501, broken, probe{err: errors.New("launchctl print gui/501/dev.skein.host-probe exited 141: error 141")})
	if asked != 501 || len(got) != 2 || !strings.Contains(got[0], "the user lookup fails (user: lookup userid 501: error 141)") || !strings.Contains(got[1], "launchd does not answer") {
		t.Fatalf("a broken host: %q", got)
	}
	for _, l := range got {
		if !strings.HasPrefix(l, "host fault: ") || !strings.HasSuffix(l, "a reboot clears it") {
			t.Errorf("not a host fault line: %q", l)
		}
	}
}
