package main

// The watch's day log: --log's file, a new one at midnight and seven kept,
// through timberjack (#3527).

import (
	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.WatchLog = daylog.Streams
}
