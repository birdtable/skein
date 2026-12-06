package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// killByName is a line that ends a process by what it is called or what its command line
// says, which reaches every process on the machine that answers to it.
var killByName = regexp.MustCompile(`\b(pkill|killall)\b|kill\b[^|;\n]*\$\(\s*pgrep|pgrep[^|;\n]*\|\s*xargs\s+kill`)

// B-681 and #806: a pattern kill from one live check reached other agents' jobs
// machine-wide, so no script and no checklist ends processes by a name. A live check saves
// each pid it starts and ends those, with scripts/live-down.
//
// What it costs when this fails: a live check ends another agent's job, and that agent
// loses what it was running with no word of why.
func TestNoScriptKillsByPattern(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	files, err := filepath.Glob(filepath.Join(root, "scripts", "*"))
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue // a folder under scripts/
		}
		read++
		for i, line := range strings.Split(string(b), "\n") {
			if killByName.MatchString(line) {
				t.Errorf("%s:%d ends a process by a name or pattern, use scripts/live-down: %s",
					strings.TrimPrefix(f, root+string(filepath.Separator)), i+1, strings.TrimSpace(line))
			}
		}
	}
	if read < 2 {
		t.Fatalf("read %d files: the guard looked at nothing", read)
	}
}

// scripts/live-down ends the processes it saved, by pid, and takes no pattern.
//
// What it costs when this fails: the teardown of a live check either leaves its processes
// running or reaches one that is not its own.
func TestLiveDownStopsOnlyWhatItSavedByPid(t *testing.T) {
	script, err := filepath.Abs("../../../scripts/live-down")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		out, err := exec.Command("sh", append([]string{script}, args...)...).CombinedOutput() //nolint:gosec // the repo's own script
		return string(out), err
	}
	file := filepath.Join(t.TempDir(), "pids")

	if out, err := run("save", file, "claude"); err == nil || !strings.Contains(out, "never a name or a pattern") {
		t.Errorf("a name was taken: %v %s", err, out)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a refused save wrote the file")
	}

	mine := exec.Command("sleep", "600")
	other := exec.Command("sleep", "600")
	for _, c := range []*exec.Cmd{mine, other} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	}
	if out, err := run("save", file, strconv.Itoa(mine.Process.Pid)); err != nil {
		t.Fatalf("save: %v %s", err, out)
	}
	if out, err := run("stop", file); err != nil || !strings.Contains(out, "asked to end") {
		t.Fatalf("stop: %v %s", err, out)
	}
	if err := mine.Wait(); err == nil {
		t.Error("the saved process was not ended")
	}
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("the other process is gone: %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("stop left the file")
	}
}
