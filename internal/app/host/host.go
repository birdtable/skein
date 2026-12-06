// Package host names the machine's own faults that take skein's controls
// down with them (#3606): the user lookup and launchd. On 30 Nov and 2 Dec
// opendirectoryd answered every lookup of the user with error 141, launchd
// refused down's bootout, and only a reboot cleared it. Its readers are
// handed in, never imported.
package host

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Probe is a label no skein loads: a launchd that works answers it "not
// loaded", and any error is launchd's own.
const Probe = "dev.skein.host-probe"

// Faults are the host's faults now, each one line, "host fault: ...", for
// doctor and for the watch to tell the operator once. lookup is the OS's
// lookup of the user with id uid, "" when it answers, nil when not read;
// svc is the person's launchd domain, nil where there is none.
func Faults(ctx context.Context, uid int, lookup func(int) string, svc spec.Service) []string {
	var out []string
	if lookup != nil {
		if why := lookup(uid); why != "" {
			out = append(out, "host fault: the user lookup fails ("+why+"), so programs that ask for the user by name fail with it; skein's own stop and down do not need it, and a reboot clears it")
		}
	}
	if svc != nil {
		if _, err := svc.State(ctx, Probe); err != nil {
			out = append(out, "host fault: launchd does not answer ("+err.Error()+"), so a watch under it can't be loaded or booted out; down stops a watch by its lock instead, and a reboot clears it")
		}
	}
	return out
}
