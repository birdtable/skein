// Command program is the reaper: program <pid> <folder> waits for the process
// pid to end, then ends what runs from folder. reaper.Start starts it.
package main

import (
	"os"
	"strconv"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest/reaper"
)

func main() {
	if len(os.Args) != 3 {
		os.Exit(2) //nolint:forbidigo // go.errors.4: this is main
	}
	pid, err := strconv.Atoi(os.Args[1])
	if err != nil || reaper.Watch(pid, os.Args[2]) != nil {
		os.Exit(1) //nolint:forbidigo // go.errors.4: this is main
	}
}
