//go:build darwin

package proc

import (
	"strconv"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// HoldAwake keeps the Mac from idle sleep while the process pid runs, and
// says what it did: AwakeHeld, AwakeKept, or why it is unheld. A hold already there for pid is kept, so a
// resume, a /clear or a compaction adds none. caffeinate starts detached,
// in a session of its own, so the hook's exit, or its timeout, leaves it
// running. It writes nothing, so it takes no folder of skein's.
func HoldAwake(_ paths.Dirs, pid int) string {
	return holdMac(awakeArgs(pid), func(args []string) (bool, error) { return holdLook(gp.Run, args) }, func(args []string) error {
		// Detached: the hold must outlive this hook, in a session of its own, so
		// the hook's exit, or its timeout, ends nothing of it.
		_, err := gp.Start(gp.Detached{Path: args[0], Args: args[1:]})
		return err
	})
}

// holdMac starts the hold args only where running says none is there.
func holdMac(args []string, running func([]string) (bool, error), start func([]string) error) string {
	there, err := running(args)
	switch {
	case err != nil:
		return unlooked(err)
	case there:
		return AwakeKept
	}
	if err := start(args); err != nil {
		return "unheld: " + err.Error()
	}
	return AwakeHeld
}

// awakeArgs is the hold for the session whose process is pid:
// caffeinate's idle-sleep assertion (-i), which ends by itself when that
// process exits (-w). A park, a stop or a crash ends the session's process,
// so the hold needs no release of its own, and the Mac sleeps once no
// session holds one (machine.toml hold_awake).
func awakeArgs(pid int) []string {
	return []string{caffeinate, "-i", "-w", strconv.Itoa(pid)}
}

// caffeinate is macOS's own, at the path the OS ships it.
const caffeinate = "/usr/bin/caffeinate"
