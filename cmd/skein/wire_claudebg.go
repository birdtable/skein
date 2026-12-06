package main

// The claude launcher, claude --bg: registered with no Runner
// of its own, so its commands are refused.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/claudebg"
	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	r := new(seam.Registry[spec.LauncherFactory])
	if err := claudebg.Register(r); err != nil {
		panic(err)
	}
	f, _ := r.Get(claudebg.Name)
	var own spec.Launchers
	if err := own.Add(claudebg.Name, f, nil); err != nil {
		panic(err)
	}
	wireLaunchers(&own)
}
