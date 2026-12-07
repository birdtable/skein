package main

// The watch's host: the machine's service manager, through
// go-proc/service, each call to it recorded, and whether the Engine's
// program its unit runs is there.

import (
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/machine"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	s, err := edges.WrapService(service.New(), recorder, edges.ServiceLink())
	if err != nil {
		panic(err)
	}
	cmd.Service = s
	cmd.Runnable = machine.Runnable
}
