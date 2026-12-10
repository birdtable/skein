package capture

import "github.com/birdtable/skein/internal/facts/derived"

func init() { derived.Register() } //nolint:gochecknoinits // the measures of this test binary, wired once, as cmd/skein's
