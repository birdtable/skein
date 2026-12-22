package wire

// The watch's day log: --log's file, a new one at midnight and seven kept,
// through timberjack.

import (
	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func wireDaylog() {
	cmd.WatchLog = daylog.Streams
}
