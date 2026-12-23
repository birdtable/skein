package standin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-proc/proc"
)

// hatchRefuses are the git variables the hatch stand-in refuses to run under:
// skein hands hatch none of them.
var hatchRefuses = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_PARAMETERS"} //nolint:gochecknoglobals // a constant list

// hatch stands in for hatch. It runs nothing of git's.
//
//	SKEIN_FAKE_HATCH_LOG    each call, as "<its folder, links followed>|<args>"
//	a git variable above    set, even to nothing: refused, 2
//	hook armed              ends $SKEIN_FAKE_HATCH_ARMED (0 unset), with a
//	                        reason on 1
//	hook arm                ends $SKEIN_FAKE_HATCH_ARM (0 unset), with a
//	                        refusal on 2
//	anything else           2
//	SKEIN_FAKE_HATCH_CHILD  a file: before all of the above, hatch ignores an
//	                        interrupt, starts a child that runs 300 s, writes
//	                        the child's pid there and waits on it
func hatch(s sys, args []string) (int, bool) {
	if file := s.env("SKEIN_FAKE_HATCH_CHILD"); file != "" {
		return hatchWaitsOnAChild(s, file)
	}
	if log := s.env("SKEIN_FAKE_HATCH_LOG"); log != "" {
		if err := appendLine(log, physicalDir()+"|"+join(args)); err != nil {
			return failed(s, err)
		}
	}
	two := append(append([]string{}, args...), "", "")[:2]
	for _, kv := range s.environ {
		if name, _, _ := strings.Cut(kv, "="); slices.Contains(hatchRefuses, name) {
			return say(s.errOut, 2, "hatch hook %s: refused: %s is set", two[1], name)
		}
	}
	switch two[0] + " " + two[1] {
	case "hook armed":
		return hatchEnds(s, "SKEIN_FAKE_HATCH_ARMED", "1", "hatch hook armed: not armed: core.hooksPath is not set")
	case "hook arm":
		return hatchEnds(s, "SKEIN_FAKE_HATCH_ARM", "2", "hatch hook arm: refused: the ref commits post-checkout")
	}
	return say(s.errOut, 2, "fake hatch: %s", join(args))
}

// hatchEnds ends a call with the code the variable holds, 0 when it is unset
// or empty, saying words first where the code is when.
func hatchEnds(s sys, variable, when, words string) (int, bool) {
	v := s.env(variable)
	if v == "" {
		v = "0"
	}
	code, err := strconv.Atoi(v)
	if err != nil {
		return say(s.errOut, 2, "fake hatch: %s=%s is not a number", variable, v)
	}
	if v == when {
		return say(s.errOut, code, "%s", words)
	}
	return code, true
}

// hatchWaitsOnAChild is a hatch that no stop signal ends, with a child
// of its own: what a stop must end whole.
func hatchWaitsOnAChild(s sys, pidFile string) (int, bool) {
	_, stop := proc.StopContext(context.Background()) //nolint:forbidigo // go.concurrency.1: the stand-in is the whole program, with no caller; a stop signal ends this context, which nobody reads, and not the process
	defer stop()
	self, err := os.Executable()
	if err != nil {
		return failed(s, err)
	}
	child, err := os.StartProcess(self, []string{self, holdArg, "300"}, &os.ProcAttr{Env: s.environ, Files: []*os.File{nil, nil, nil}}) //nolint:forbidigo // cli.process.1: the stand-in starts only itself, as the program's child, never a program skein runs
	if err != nil {
		return failed(s, err)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(child.Pid)+"\n"), 0o600); err != nil {
		_ = child.Kill()    //nolint:errcheck // nobody can be told its pid, so it is ended here; one already gone is the end asked for
		_, _ = child.Wait() //nolint:errcheck // as above
		return failed(s, err)
	}
	_, _ = child.Wait() //nolint:errcheck // however the child ends, hatch ends after it
	return 0, true
}

// physicalDir is the folder the stand-in runs in with its links followed,
// the shell's pwd -P, and the folder as the system gives it where they cannot be.
func physicalDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(wd); err == nil {
		return resolved
	}
	return wd
}
