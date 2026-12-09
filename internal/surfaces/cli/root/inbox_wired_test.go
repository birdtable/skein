package root

import "github.com/birdtable/skein/internal/facts/inbox"

// the tests hold an agent's notes in memory, the Store's fake, where the
// binary holds them in the Engine's table
func init() { inbox.Use(inbox.NewMemory()) } //nolint:gochecknoinits // the Store of this test binary, wired once
