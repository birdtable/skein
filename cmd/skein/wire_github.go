package main

// The forge's tickets, read only, recorded.

import (
	"github.com/birdtable/skein/internal/adapters/forge/github"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	d, _ := readDirs() //nolint:errcheck // folders not read are a Reader with no state folder, which keeps no shared cache
	f, err := edges.WrapForge(github.Reader{StateDir: d.State}, recorder, edges.Link{Adapter: "forge/github", Direction: "out, network",
		Protocol: "gh over HTTPS, read-only", R9: "closed at the gate"})
	if err != nil {
		panic(err)
	}
	tickets.Set(f)
}
