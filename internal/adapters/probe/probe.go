// Package probe runs a machine's [[probe]] command once: the program by
// the name its argv gives, looked up on the PATH of the process that runs
// it, with a bare environment, a folder of skein's own and the probe's timeout. go-proc's Run
// holds the bounds: the deadline, the output cap and the stop of the whole
// tree, so a probe that hangs or forks leaves no process behind. What is
// ours is the table from how the run ended to passed, failed or unread, and
// the redaction of what it wrote. It is the one place skein runs a probe's
// program (R8), and it decides nothing: when, and whom a failure is told to,
// are internal/engine/host/process's.
package probe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MaxOutput is how many bytes of a probe's output its record keeps, the
// last ones.
const MaxOutput = 4 << 10

// readCap is the most go-proc reads of each stream before it ends the run:
// far past what is kept, since a failing command often says much.
const readCap = 8 << 20

// Runner is spec.ProbeRun over go-proc, as its RunProbe method.
type Runner struct{}

// RunProbe runs c.
func (Runner) RunProbe(ctx context.Context, c spec.ProbeCmd) spec.ProbeResult {
	if len(c.Argv) == 0 || c.Timeout <= 0 {
		return unread("it has no command or no time to run in")
	}
	if c.Dir != "" {
		if err := os.MkdirAll(c.Dir, 0o700); err != nil {
			return unread("its folder cannot be made: " + err.Error())
		}
	}
	path, err := exec.LookPath(c.Argv[0])
	if err != nil {
		return unread(err.Error())
	}
	res, err := proc.Run(ctx, proc.Cmd{
		Path:      path,
		Args:      c.Argv[1:],
		Dir:       c.Dir,
		Env:       proc.Bare(),
		Timeout:   c.Timeout,
		MaxOutput: readCap,
	})
	return judge(res, err)
}

// judge is the table from how a run ended to its outcome.
func judge(res proc.Result, err error) spec.ProbeResult {
	var ended proc.Ended
	switch {
	case errors.As(err, &ended):
		return unread(ended.Error())
	case err != nil:
		return unread(err.Error())
	case res.End != proc.EndExited:
		return unread(fmt.Sprintf("it ended by %s", res.End))
	case res.Code == 0:
		return spec.ProbeResult{Outcome: spec.ProbePassed}
	}
	return failed(res.Code, strings.TrimSpace(string(res.Stdout)+string(res.Stderr)))
}

// failed is a run that exited code with out: redacted first, so a secret cut
// by the cap is never half kept, then capped.
func failed(code int, out string) spec.ProbeResult {
	return spec.ProbeResult{Outcome: spec.ProbeFailed, Code: code, Output: trim(redact.Shapes().String(out))}
}

// trim keeps the last MaxOutput bytes of s: what a failing command says
// last is usually why.
func trim(s string) string {
	if len(s) > MaxOutput {
		return s[len(s)-MaxOutput:]
	}
	return s
}

func unread(why string) spec.ProbeResult {
	return spec.ProbeResult{Outcome: spec.ProbeUnread, Why: why}
}
