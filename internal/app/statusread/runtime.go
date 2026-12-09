package statusread

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RuntimeDrift is status's line when this machine runs a runtime
// version skein has not read: the runtime's tested versions, the newest of
// which its release was proven on. It is "" when the machine runs one skein
// has read, and when the version can't be read, which doctor names.
func RuntimeDrift(ctx context.Context) string {
	version, err := RuntimeVersion(ctx)
	if err != nil {
		return ""
	}
	return driftLine(version, spec.Wired.Runtime("").Doctor.TestedVersions())
}

// RuntimeVersion reads the version of the machine's runtime. A test hands
// status the version it reads here, never through the environment.
var RuntimeVersion = func(ctx context.Context) (string, error) { //nolint:gochecknoglobals // a seam for the command's test
	info, err := spec.Wired.Runtime("").Maker.Make(nil, nil, nil).Detect(ctx)
	return info.Version, err
}

// driftLine is the line for version against tested, "" when tested holds it.
func driftLine(version string, tested []string) string {
	if len(tested) == 0 || slices.Contains(tested, version) {
		return ""
	}
	return fmt.Sprintf("the runtime %s is not a version this skein was proven on (%s); skein doctor says more", version, tested[len(tested)-1])
}
