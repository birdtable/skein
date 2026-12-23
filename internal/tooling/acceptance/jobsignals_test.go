package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/sandbox"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary, with signal 0 alone for a process outside the job: where
// the system gives the block, a job's command, a child of it and a job it
// starts in turn are refused it, and a job with signals_outside = true is not;
// where it gives none every job may, and says so. The step that sets the block
// ends on its errors. On each system a command ends its own child and one in a
// session of its own. Inside a confined run it skips: all it starts shares
// that run's block, so nothing is outside. No hosted run is confined, and a
// skip there is red, being off its allowed-skips list.
//
// What it costs when this fails: a test that kills by a wrong number ends the
// Engine, every fleet's sessions and the terminals, twice on 22 Dec, or a
// job can't end what it started.
func TestAJobSignalsOnlyItsOwnProcesses(t *testing.T) {
	t.Parallel()
	if os.Getenv(spec.EnvConfined) != "" {
		t.Skip("inside a confined skein job, where every process this test starts shares one block; a run outside skein job holds it") //nolint:forbidigo // tests.admission.5: skein's own marker says it, never a command that failed
	}
	_, env, _ := grown(t)
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, enginetest.Machine("[jobs.tests]\nslots = 1\n\n[jobs.inner]\nslots = 1\n\n[jobs.restart]\nslots = 1\nsignals_outside = true\n"), 0o600)
	_, err := sandbox.CheckSignals() // sets and starts nothing
	blocked := err == nil

	outside := exec.CommandContext(t.Context(), "sleep", "300")
	if err := outside.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = outside.Process.Kill(); _ = outside.Wait() })
	reach := []string{"sh", "-c", `echo reached; kill -0 "$1"`, "sh", strconv.Itoa(outside.Process.Pid)}
	caller := asCaller(env, "builder-2")
	job := func(args ...string) clitest.Result {
		return clitest.RunIn(t, isolate.TempDir(t), caller, append([]string{"job"}, args...)...)
	}
	skein := func(args ...string) clitest.Result {
		return clitest.RunIn(t, isolate.TempDir(t), caller, args...)
	}
	// the command ran: without it, a job that refuses its command ends as a refused signal does
	reached := func(r clitest.Result) bool { return strings.Contains(r.Stdout, "reached\n") }
	const open, held = "this run is not confined, it can signal any process of yours", "could signal only its own processes"

	for name, args := range map[string][]string{
		"a job": append([]string{"tests", "--"}, reach...),
		// a child of the held program is held as the program is
		"a job's child":  {"tests", "--", "sh", "-c", `sh -c 'echo reached; kill -0 "$1"' sh "$1"; exit $?`, "sh", strconv.Itoa(outside.Process.Pid)},
		"a job in a job": append([]string{"tests", "--", clitest.Binary(t), "job", "inner", "--"}, reach...),
	} {
		r := job(args...)
		if !reached(r) || (r.Code != 0) != blocked || strings.Contains(r.Stderr, held) != blocked || strings.Contains(r.Stderr, open) == blocked {
			t.Errorf("%s, on a system with the block %v: signal 0 to a process outside ended %d, its command ran %v\n%s", name, blocked, r.Code, reached(r), r.Out())
		}
	}
	if r := job(append([]string{"restart", "--"}, reach...)...); !reached(r) || r.Code != 0 || !strings.Contains(r.Stderr, open+": [jobs.restart]") {
		t.Errorf("a job that opts out: exit %d\n%s", r.Code, r.Out())
	}
	// the step ends on every error of its block: a program that is not there, and one not named in full
	for _, program := range []string{filepath.Join(isolate.TempDir(t), "gone"), "gone"} {
		r := skein(names.Confine, filepath.Join(isolate.TempDir(t), "report"), program)
		if r.Code == 0 || r.Stderr == "" {
			t.Errorf("the step for %q: exit %d\n%s", program, r.Code, r.Out())
		}
	}
	if r := job(); !strings.Contains(r.Out(), "restart: signals_outside = true") {
		t.Errorf("skein job does not name the job that opts out:\n%s", r.Out())
	}
	for name, child := range map[string]string{
		"its own child":                   `sleep 300 & `,
		"a child in a session of its own": `perl -MPOSIX -e 'POSIX::setsid() > 0 or exit 9; exec "sleep", "300"' & sleep 1; `,
	} {
		if r := job("tests", "--", "sh", "-c", child+`kill "$!" || exit 7; wait "$!"; [ "$?" -eq 143 ]`); r.Code != 0 {
			t.Errorf("a job could not end %s: exit %d\n%s", name, r.Code, r.Out())
		}
	}
}
