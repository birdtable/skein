package main

// The config files the hook's decisions read, the roster's layers and
// machine.toml, each read only where no other account can write it: the
// machine file's reader, handed in, so the roster's checks import none of it.

import "github.com/birdtable/skein/internal/machine"

func init() { //nolint:gochecknoinits // registers the reader, as transcripts.go does
	machine.Wire()
}
