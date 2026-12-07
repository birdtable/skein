package cmd

import "github.com/birdtable/skein/internal/kernel/spec"

// EngineNotices is the client of the notices of skein-engine's socket in a
// state folder, which a watch round tells once through: nil reaches none.
var EngineNotices func(state string) spec.Notices //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// engineNotices are the notices of skein-engine's socket in state, nil where
// none is wired, and a round then tells nothing.
func engineNotices(state string) spec.Notices {
	if EngineNotices == nil {
		return nil
	}
	return EngineNotices(state)
}
