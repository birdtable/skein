package proc

// The command lines of one program (#3594, #3595), for the runtime that
// names it (R8), which reads its own flags from them and drops the rest.
// They are never shown or logged: arguments are where secrets travel, and
// ReadTable never reads them.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// linux is the GOOS whose /proc holds each process's command line.
const linux = "linux"

// psMaxOutput is the most of ps's table read back: a full table on a busy
// machine is well under a megabyte.
const psMaxOutput = 16 << 20

// Args are the live processes whose program's base name is program, each
// with its command line: ps on macOS, /proc's cmdline on Linux, gopsutil on
// Windows (args_windows.go). It is an error only when the table could not be
// read at all, and ps's read ends with ctx or after 5s.
func Args(ctx context.Context, program string) ([]spec.ProcArgs, error) {
	switch runtime.GOOS {
	case linux:
		return linuxArgs("/proc", program)
	case "windows":
		return windowsArgs(ctx, program)
	}
	ps, err := exec.LookPath("ps")
	if err != nil {
		return nil, err
	}
	// -ww: the whole line, never cut to a width
	r, err := gp.Run(ctx, gp.Cmd{
		Path: ps, Args: []string{"-A", "-ww", "-o", "pid=,args="},
		Env:     append(os.Environ(), "LC_ALL=C"), //nolint:forbidigo // this process's environment, as os/exec gave ps, in the C locale
		Timeout: 5 * time.Second, MaxOutput: psMaxOutput,
	})
	switch {
	case err != nil:
		return nil, err
	case r.Code != 0:
		return nil, fmt.Errorf("ps: exit status %d", r.Code)
	}
	return parseArgs(r.Stdout, program)
}

// parseArgs reads ps's lines, a pid then the command line, and keeps the
// lines of program. ps joins the words with spaces, so a word that held one
// is split: the flags a runtime reads take values without them.
func parseArgs(out []byte, program string) ([]spec.ProcArgs, error) {
	var got []spec.ProcArgs
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		n++
		if filepath.Base(f[1]) == program {
			got = append(got, spec.ProcArgs{PID: pid, Argv: f[1:]})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("ps listed no processes")
	}
	return got, nil
}

// linuxArgs reads /proc/<pid>/cmdline for every pid under root, its words
// split at NUL as the process was handed them. A process gone between the
// listing and the read is skipped.
func linuxArgs(root, program string) ([]spec.ProcArgs, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var got []spec.ProcArgs
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, e.Name(), "cmdline")) //nolint:gosec // /proc/<pid>/cmdline
		if err != nil || len(b) == 0 {
			continue
		}
		argv := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		if filepath.Base(argv[0]) == program {
			got = append(got, spec.ProcArgs{PID: pid, Argv: argv})
		}
	}
	return got, nil
}
