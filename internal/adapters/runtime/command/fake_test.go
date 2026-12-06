package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The command runtime's tests run no agent CLI but testdata/fake/cli, the
// stand-in that prints testdata/stream.jsonl: a test's [runtime.command]
// argv names it, as a project's names its own CLI, so no variable of
// skein's points at it.
const (
	fakeCLI    = "testdata/fake/cli"
	fakeStream = "testdata/stream.jsonl"
)

// ran is the fake run with args in dir, with an environment of only what
// testkit lets through and env: its stdout, its stderr and its exit code.
func ran(t *testing.T, dir string, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	p, err := filepath.Abs(fakeCLI)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), p, args...) //nolint:gosec // the fake under testdata, its words the test's own
	cmd.Dir = dir
	cmd.Env = append(testkit.Clean(os.Environ()), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		t.Fatalf("the fake did not run: %v", err)
	}
	return out.String(), errb.String(), code
}

// kinds is each line's type in a JSON stream, in order, and fails on a line
// that is not a JSON object with one.
func kinds(t *testing.T, stream string) []string {
	t.Helper()
	var out []string
	for l := range strings.SplitSeq(strings.TrimSuffix(stream, "\n"), "\n") {
		if l == "" {
			continue
		}
		var v struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(l), &v); err != nil || v.Type == "" {
			t.Fatalf("a line that is no JSON object with a type: %q (%v)", l, err)
		}
		out = append(out, v.Type)
	}
	return out
}

// The fake prints the recorded stream for a scenario and exits with the code
// it is given: run prints the whole of it, session start, tool use, usage
// and end, died the lines before its usage line, silent none, each with
// code 0 when none is given. A scenario or a code it does not know is
// refused on stderr with exit 64 and no line. Each call writes its folder
// and words to FAKE_CLI_LOG, so a runtime test sees the argv and dir it was
// started with.
//
// What it costs when this fails: the command runtime is tested against a
// stream no CLI prints, or a test that should see a CLI fail sees it pass,
// and the runtime meets a real CLI's ending untested.
func TestTheFakePrintsTheStreamForAScenario(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile(fakeStream)
	if err != nil {
		t.Fatal(err)
	}
	whole := kinds(t, string(recorded))
	for _, k := range []string{"session.start", "tool.use", "usage", "session.end"} {
		if !slices.Contains(whole, k) {
			t.Fatalf("the recorded stream has no %s line: %q", k, whole)
		}
	}
	if whole[0] != "session.start" || whole[len(whole)-1] != "session.end" {
		t.Fatalf("the recorded stream runs %q: want session start first and end last", whole)
	}
	usage := slices.Index(whole, "usage")

	dir := isolate.TempDir(t)
	log := filepath.Join(isolate.TempDir(t), "calls")
	env := []string{"FAKE_CLI_LOG=" + log}
	for _, c := range []struct {
		args  []string
		out   string
		kinds []string
		code  int
	}{
		{[]string{"run"}, string(recorded), whole, 0},
		{[]string{"run", "7"}, string(recorded), whole, 7},
		{[]string{"died", "3"}, "", whole[:usage], 3},
		{[]string{"silent", "0"}, "", nil, 0},
	} {
		out, stderr, code := ran(t, dir, env, c.args...)
		if code != c.code || stderr != "" {
			t.Errorf("%q: exit %d, stderr %q; want exit %d and no stderr", c.args, code, stderr, c.code)
		}
		if c.out != "" && out != c.out {
			t.Errorf("%q printed\n%s\nwant the recorded stream", c.args, out)
		}
		if got := kinds(t, out); !slices.Equal(got, c.kinds) {
			t.Errorf("%q printed lines of %q, want %q", c.args, got, c.kinds)
		}
	}
	for _, args := range [][]string{{"nope"}, {}, {"run", "x"}} {
		out, stderr, code := ran(t, dir, env, args...)
		if code != 64 || out != "" || !strings.Contains(stderr, "the fake cli refuses") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit 64, no line and the refusal", args, code, out, stderr)
		}
	}

	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(calls), "\n"); first != dir+" run" {
		t.Errorf("the log's first call is %q, want %q, the folder and the words", first, dir+" run")
	}
}
