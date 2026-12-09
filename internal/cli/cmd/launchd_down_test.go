package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// #3606: doctor, and the watch on its round, name the host's own faults:
// a user lookup that fails and a launchd that does not answer, each once,
// with what still works and that a reboot clears it. A healthy host has
// none.
//
// What it costs when this fails: every control fails at once with no common
// cause named, and each seat diagnoses it alone, as on 30 Nov and 2 Dec.
func TestDoctorNamesAHostFault(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	ctx := context.Background()
	if got := hostFaults(ctx); len(got) != 0 {
		t.Fatalf("a healthy host: %q", got)
	}
	swap(t, &UserLookup, func(int) string { return "user: lookup userid 501: error 141" })
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_FAULT", "141")
	got := hostFaults(ctx)
	if len(got) != 2 || !strings.Contains(got[0], "the user lookup fails (user: lookup userid 501: error 141)") ||
		!strings.Contains(got[1], "launchd does not answer") || !strings.Contains(got[1], "error 141") {
		t.Fatalf("a broken host: %q", got)
	}
	for _, l := range got {
		if !strings.HasPrefix(l, "host fault: ") || !strings.Contains(l, "a reboot clears it") {
			t.Errorf("not a host fault line: %q", l)
		}
	}
	r := ReadDoctor(ctx, time.Now, "")
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "host fault: the user lookup fails") {
		t.Errorf("doctor's warnings lack the fault: %q", r.Warnings)
	}
}
