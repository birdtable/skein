//go:build windows

package proc

// The command lines of one program on Windows (#3461), which has no ps and
// no /proc: gopsutil's process list, each process's name matched first, so
// only the program's own command lines are read, and node's: an npm install
// of a program runs as node.exe with the package's entry script in its
// arguments, and a launch check that missed those would let two processes
// open one transcript (R4). go-proc's table reads no arguments, and has no
// public read of them.

import (
	"context"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// windowsArgs are the live processes whose image is program, or program.exe,
// each with its command line as Windows splits it. A process gone, or one
// skein may not open, between the listing and the read is skipped.
func windowsArgs(ctx context.Context, program string) ([]spec.ProcArgs, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	all, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var got []spec.ProcArgs
	for _, p := range all {
		name, err := p.NameWithContext(ctx)
		if err != nil || !isImage(name, program) && !isImage(name, "node") {
			continue
		}
		argv, err := p.CmdlineSliceWithContext(ctx)
		if err != nil || len(argv) == 0 {
			continue
		}
		if argv, ok := programLine(name, argv, program); ok {
			got = append(got, spec.ProcArgs{PID: int(p.Pid), Argv: argv})
		}
	}
	return got, nil
}

// entries are the npm entry scripts of a program, by its name: the script
// node runs, through the npm shim or by hand, for an npm install.
var entries = map[string][]string{"claude": {"@anthropic-ai/claude-code/cli.js"}}

// programLine is argv as program's command line: as it is for program's own
// image; for node's, from the argument that names program's entry script on,
// so that script stands where the program would and node's own flags are
// dropped, and no line at all where no argument names it.
func programLine(name string, argv []string, program string) ([]string, bool) {
	if isImage(name, program) {
		return argv, true
	}
	for i, a := range argv {
		a = strings.ToLower(strings.ReplaceAll(a, `\`, "/"))
		for _, e := range entries[program] {
			if strings.HasSuffix(a, e) {
				return argv[i:], true
			}
		}
	}
	return nil, false
}

// isImage is whether name, a process's image name, is program's: Windows
// names it with its .exe and folds case.
func isImage(name, program string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.ToLower(name), ".exe"), program)
}
