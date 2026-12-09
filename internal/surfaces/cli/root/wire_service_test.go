package root

// The Engine's host, launchd's gui domain, as cmd/skein's wire_service.go hands
// it in.

import (
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	cmd.UseService(service.New())
}
