package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// killByName is a line that ends a process by what it is called or what its command line
// says, which reaches every process on the machine that answers to it.
var killByName = regexp.MustCompile(`\b(pkill|killall)\b|kill\b[^|;\n]*\$\(\s*pgrep|pgrep[^|;\n]*\|\s*xargs\s+kill`)

// A pattern kill from one live check reached other agents' jobs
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
	dir := t.TempDir()
	file := filepath.Join(dir, "pids")

	if out, err := run("save", file, "claude"); err == nil || !strings.Contains(out, "never a name or a pattern") {
		t.Errorf("a name was taken: %v %s", err, out)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a refused save wrote the file")
	}

	// each is reaped as it ends, so one that ended has no pid left to save
	start := func() (pid string, ended <-chan struct{}) {
		c, done := exec.CommandContext(t.Context(), "sleep", "600"), make(chan struct{})
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { defer close(done); _ = c.Wait() }()
		t.Cleanup(func() { _ = c.Process.Kill(); <-done })
		return strconv.Itoa(c.Process.Pid), done
	}
	mine, ended := start()
	other, _ := start()

	// a pid saved with another start is a process that took the pid since
	reused := filepath.Join(dir, "reused")
	if err := os.WriteFile(reused, []byte(other+"\t1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run("stop", reused); err != nil || !strings.Contains(out, "left alone") {
		t.Errorf("a pid another process has now: %v %s", err, out)
	}
	if out, err := run("save", file, mine); err != nil {
		t.Fatalf("save: %v %s", err, out)
	}
	if out, err := run("stop", file); err != nil || !strings.Contains(out, "was stopped") {
		t.Fatalf("stop: %v %s", err, out)
	}
	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		t.Error("the saved process was not ended")
	}
	if out, err := run("save", filepath.Join(dir, "other"), other); err != nil {
		t.Errorf("the other process is gone: %v %s", err, out)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("stop left the file")
	}
}
