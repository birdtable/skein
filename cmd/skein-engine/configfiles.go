package main

// The config files the hook's decisions read, the roster's layers and
// machine.toml, each read only where no other account can write it, and the
// starter kinds built into the binary: the machine file's reader, handed in
// with the roster reader's starters and key lines, so the roster's checks
// import none of them.

import (
	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/machine"
)

func init() { //nolint:gochecknoinits // registers the reader, as transcripts.go does
	machine.Wire(rosterread.Reader{})
}
