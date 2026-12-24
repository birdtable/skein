package standin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// launchctl stands in for launchctl. It loads nothing and runs no program:
// each loaded job is a file under $SKEIN_FAKE_LAUNCHCTL_DIR/jobs, named by its
// label, holding the plist's path, then a pid (0 when none runs), and then its
// last exit reason, if it has one.
//
//	SKEIN_FAKE_LAUNCHCTL_DIR    the jobs, and calls.log, every call
//	bootstrap gui/<uid> <path>  loads <path>'s Label, pid 4242; 17 when loaded
//	print-disabled gui/<uid>    the list of disabled labels, which holds none
//	bootout gui/<uid>/<label>   unloads it; 113 when nothing has
//	bootout gui/<uid> <path>    unloads <path>'s Label, the same way
//	print gui/<uid>/<label>     its path and pid, and with no pid its state
//	                            and last exit reason; 113 when nothing has
//	kickstart -k gui/<uid>/<l>  a new pid, or with SKEIN_FAKE_LAUNCHCTL_CODESIGN
//	                            set none and the last exit reason
//	                            OS_REASON_CODESIGNING, as launchd's first spawn
//	                            after -k did on macOS; a bootstrap's too
//	kickstart gui/<uid>/<l>     a new pid, the reason cleared
//	SKEIN_FAKE_LAUNCHCTL_BUSY   N: the first N bootstraps fail with 5, Input/output
//	                            error, loading nothing, as launchd's did while the
//	                            label it replaced was still going away
//	SKEIN_FAKE_LAUNCHCTL_PAUSED set: a kickstart leaves a job that does not run,
//	                            or with -k any, with no pid, as launchd does
//	                            until a unit's pause is over
//	SKEIN_FAKE_LAUNCHCTL_FAULT  set: every call fails with error 141, as
//	                            launchd did when the host's user lookups
//	                            failed on 30 Nov
func launchctl(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_LAUNCHCTL_DIR")
	if d == "" {
		return say(s.errOut, 1, "the fake launchctl needs SKEIN_FAKE_LAUNCHCTL_DIR")
	}
	jobs := filepath.Join(d, "jobs")
	if err := os.MkdirAll(jobs, 0o755); err != nil { //nolint:gosec // G301: the test's own folder
		return failed(s, err)
	}
	if err := appendLine(filepath.Join(d, "calls.log"), strings.Join(args, " ")); err != nil {
		return failed(s, err)
	}
	if s.env("SKEIN_FAKE_LAUNCHCTL_FAULT") != "" {
		return say(s.errOut, 141, "fake launchctl: error 141")
	}
	c := call{s, jobs, args}
	switch c.arg(0) {
	case "bootstrap":
		return c.bootstrap()
	case "bootout":
		return c.bootout()
	case "print":
		return c.print()
	case "kickstart":
		return c.kickstart()
	case "print-disabled":
		return say(c.out, 0, "disabled services = {\n}")
	}
	return say(s.errOut, 64, "fake launchctl: no such call: %s", strings.Join(args, " "))
}

// call is one launchctl call: its process, its jobs folder and its arguments.
type call struct {
	sys
	jobs string
	args []string
}

// arg is the call's i'th argument, "" past its end.
func (c call) arg(i int) string {
	if i < len(c.args) {
		return c.args[i]
	}
	return ""
}

func (c call) bootstrap() (int, bool) {
	if busy, err := c.busy(); err != nil {
		return failed(c.sys, err)
	} else if busy {
		return say(c.errOut, 5, "Bootstrap failed: 5: Input/output error")
	}
	l, err := plistLabel(c.arg(2))
	if err != nil || l == "" {
		return say(c.errOut, 5, "fake launchctl: no Label in %s", c.arg(2))
	}
	if _, err := os.Stat(filepath.Join(c.jobs, l)); err == nil {
		return say(c.errOut, 17, "Bootstrap failed: 17: File exists")
	}
	if c.env("SKEIN_FAKE_LAUNCHCTL_CODESIGN") != "" {
		return c.written(writeJob(c.jobs, l, job{path: c.arg(2), reason: "OS_REASON_CODESIGNING"}))
	}
	return c.written(writeJob(c.jobs, l, job{path: c.arg(2), pid: 4242}))
}

// busy is whether this bootstrap is one of the first SKEIN_FAKE_LAUNCHCTL_BUSY,
// counted in the busy file beside calls.log.
func (c call) busy() (bool, error) {
	n, err := strconv.Atoi(c.env("SKEIN_FAKE_LAUNCHCTL_BUSY"))
	if err != nil || n <= 0 {
		return false, nil //nolint:nilerr // no count is no busy bootstrap
	}
	file := filepath.Join(filepath.Dir(c.jobs), "busy")
	b, _ := os.ReadFile(file)                             //nolint:gosec,errcheck // G304: the test's own folder; none yet is 0 so far
	done, _ := strconv.Atoi(strings.TrimSpace(string(b))) //nolint:errcheck // an unreadable count is 0
	if done >= n {
		return false, nil
	}
	return true, os.WriteFile(file, []byte(strconv.Itoa(done+1)), 0o644) //nolint:gosec // G306: the test's own folder
}

func (c call) bootout() (int, bool) {
	l := label(c.arg(1))
	if len(c.args) >= 3 {
		l, _ = plistLabel(c.arg(2)) //nolint:errcheck // no Label is no job, as the script read it
	}
	if err := os.Remove(filepath.Join(c.jobs, l)); err != nil || l == "" {
		return say(c.errOut, 113, "Boot-out failed: 113: Could not find service")
	}
	return 0, true
}

func (c call) print() (int, bool) {
	l := label(c.arg(1))
	j, ok := readJob(c.jobs, l)
	if !ok {
		return say(c.errOut, 113, "Could not find service %q in domain", l)
	}
	state := "running"
	if j.pid == 0 {
		state = "not running"
		if j.reason != "" {
			state = "spawn scheduled"
		}
	}
	b := fmt.Sprintf("%s = {\n\tactive count = 1\n\tpath = %s\n\tstate = %s\n\targuments = {\n\t\tskein\n\t}\n", c.arg(1), j.path, state)
	if j.pid != 0 {
		b += fmt.Sprintf("\tpid = %d\n", j.pid)
	}
	if j.reason != "" {
		b += fmt.Sprintf("\tlast exit reason = %s\n", j.reason)
	}
	return say(c.out, 0, "%s}", b)
}

func (c call) kickstart() (int, bool) {
	target, kill := c.arg(1), c.arg(1) == "-k"
	if kill {
		target = c.arg(2)
	}
	l := label(target)
	j, ok := readJob(c.jobs, l)
	if !ok {
		return say(c.errOut, 113, "Could not find service")
	}
	if kill && c.env("SKEIN_FAKE_LAUNCHCTL_CODESIGN") != "" {
		return c.written(writeJob(c.jobs, l, job{path: j.path, reason: "OS_REASON_CODESIGNING"}))
	}
	if c.env("SKEIN_FAKE_LAUNCHCTL_PAUSED") != "" {
		if j.pid != 0 && !kill {
			return 0, true // it runs, so there is nothing to start
		}
		return c.written(writeJob(c.jobs, l, job{path: j.path}))
	}
	return c.written(writeJob(c.jobs, l, job{path: j.path, pid: j.pid + 1}))
}

// written ends a call that wrote a job: 0, or the stand-in's own failure.
func (c call) written(err error) (int, bool) {
	if err != nil {
		return failed(c.sys, err)
	}
	return 0, true
}

// job is one loaded job's file.
type job struct {
	path   string
	pid    int
	reason string
}

// label is the last part of a gui/<uid>/<label> target.
func label(target string) string { return target[strings.LastIndex(target, "/")+1:] }

// labelKey is a plist's Label: the string after its key, on its line or
// the next, as launchctl's own reading of a plist skein wrote finds it.
var labelKey = regexp.MustCompile(`<key>Label</key>\s*<string>([^<]*)</string>`)

func plistLabel(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the plist skein under test wrote
	if err != nil {
		return "", err
	}
	m := labelKey.FindSubmatch(b)
	if m == nil {
		return "", errors.New("no Label")
	}
	return string(m[1]), nil
}

func readJob(jobs, l string) (job, bool) {
	b, err := os.ReadFile(filepath.Join(jobs, l)) //nolint:gosec // G304: a job this stand-in wrote
	if err != nil || l == "" {
		return job{}, false
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	j := job{path: lines[0]}
	if len(lines) > 1 {
		j.pid, _ = strconv.Atoi(lines[1]) //nolint:errcheck // a pid it cannot read is none, as the script's arithmetic read it
	}
	if len(lines) > 2 {
		j.reason = lines[2]
	}
	return j, true
}

func writeJob(jobs, l string, j job) error {
	body := fmt.Sprintf("%s\n%d\n", j.path, j.pid)
	if j.reason != "" {
		body += j.reason + "\n"
	}
	return os.WriteFile(filepath.Join(jobs, l), []byte(body), 0o644) //nolint:gosec // G306: the test's own folder
}
