package spool

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Source is the spool under Dirs as a spec.EventSource: what cmd/skein
// hands a package that reads events, as it hands it a RunSource, so the
// package never imports this one (D1).
type Source struct {
	Dirs paths.Dirs
}

// Between is Between under s's folders.
func (s Source) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return Between(s.Dirs, project, from, to)
}

// The spool is an event source.
var _ spec.EventSource = Source{}
