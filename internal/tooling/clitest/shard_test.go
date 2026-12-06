package clitest

import (
	"bufio"
	"encoding/json"
	stdmaps "maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// shardEvent is one line of go test -json.
type shardEvent struct {
	Action, Test, Output string
}

// shardRun is go test -json over testdata/shard, the fixture whose TestMain shards, with three
// children at once and env added: each test and the package with its last pass or fail, and
// every line the run printed.
func shardRun(t *testing.T, env []string, args ...string) (ends map[string]string, out string) {
	t.Helper()
	c := exec.Command("go", slices.Concat([]string{"test", "-count=1", "-json"}, args, []string{"./testdata/shard"})...) //nolint:gosec,noctx // go, with arguments built here
	c.Env = slices.Concat(testkit.Clean(os.Environ()), []string{ShardsVar + "=3"}, env)
	b, _ := c.CombinedOutput() // a red run is a case here; the events say which
	ends = map[string]string{}
	var all strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		var e shardEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			all.WriteString(sc.Text() + "\n") // a build error, not an event
			continue
		}
		all.WriteString(e.Output)
		if e.Action == "pass" || e.Action == "fail" || e.Action == "skip" {
			name := e.Test
			if name == "" {
				name = "package"
			}
			ends[name] = e.Action
		}
	}
	return ends, all.String()
}

// #3450: Shard runs a package's tests in child processes, side by side. The tests a -run names
// are the tests that run, each once, in more than one process; and go test -json reads the run
// as one, a pass for each test and for the package.
func TestShardRunsTheNamesARunGivesInChildren(t *testing.T) {
	t.Parallel()
	ends, out := shardRun(t, nil, "-run", "TestOne|TestTwo|TestThree|TestRed|TestSub")
	want := map[string]string{"TestOne": "pass", "TestTwo": "pass", "TestThree": "pass", "TestRed": "pass",
		"TestSub": "pass", "TestSub/a": "pass", "TestSub/b": "pass", "package": "pass"}
	if !stdmaps.Equal(ends, want) {
		t.Errorf("the sharded run ended %v, want %v:\n%s", ends, want, out)
	}
	pids := map[string]bool{}
	for _, m := range regexp.MustCompile(`pid (\d+)`).FindAllStringSubmatch(out, -1) {
		pids[m[1]] = true
	}
	if len(pids) < 2 {
		t.Errorf("the tests ran in %d process(es), want more than one:\n%s", len(pids), out)
	}
}

// #3450: a red child fails the run, and the run names the tests its chunk held; the other
// children's tests still pass.
func TestARedChildFailsTheShardedRun(t *testing.T) {
	t.Parallel()
	ends, out := shardRun(t, []string{"SHARD_FIXTURE_RED=1"})
	if ends["package"] != "fail" || ends["TestRed"] != "fail" || ends["TestOne"] != "pass" {
		t.Errorf("a red child: the run ended %v, want the package and TestRed failed, TestOne passed:\n%s", ends, out)
	}
	if !regexp.MustCompile(`a child ended red \(.*\); its tests: .*\bTestRed\b`).MatchString(out) {
		t.Errorf("the run does not name the red child's tests:\n%s", out)
	}
}

// #3450, #813: a -run that matches nothing says so, as an unsharded run does, and never passes
// silently.
func TestAShardedRunThatMatchesNothingSaysSo(t *testing.T) {
	t.Parallel()
	ends, out := shardRun(t, nil, "-run", "TestNoSuchTest")
	if !strings.Contains(out, "no tests to run") {
		t.Errorf("a -run matching nothing did not say so (ended %v):\n%s", ends, out)
	}
}
