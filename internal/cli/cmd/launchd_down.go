package cmd

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/app/host"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// UserLookup is the OS's lookup of the user with an id, "" when it answers:
// the host probe's, which cmd/skein registers and a test makes fail.
var UserLookup func(uid int) string //nolint:gochecknoglobals // registry: cmd/skein registers it and a test makes it fail

// hostFaults are the machine's own faults now, for doctor (#3606).
func hostFaults(ctx context.Context) []string {
	var svc spec.Service
	if launchdHere && !systemdHere { // the probe is launchd's
		svc = launchd()
	}
	return host.Faults(ctx, os.Getuid(), UserLookup, svc) //nolint:forbidigo // launchd names a user's domain by this id
}

// hostFindings are hostFaults as the watch's round tells them: once to the
// operator, until they clear.
func hostFindings(ctx context.Context) []watch.Finding {
	var out []watch.Finding
	for _, f := range hostFaults(ctx) {
		out = append(out, watch.HostFinding(f))
	}
	return out
}
