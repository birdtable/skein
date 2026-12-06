package cmd

import "github.com/birdtable/skein/internal/plan"

// watchGap is the watch's plan.Gap, a variable so that a test of what a
// later round does need not wait it out.
var watchGap = plan.Gap //nolint:gochecknoglobals // test seam: fleet_test swaps it, as park.go's waits are swapped, moved from fleetwatch.go
