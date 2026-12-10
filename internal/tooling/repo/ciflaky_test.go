package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// weeklyGuards are the openings weekly-hunt.yml's jobs may take: the nightly's guard, alone, with
// a further condition, and for report, which runs after a red job too.
func weeklyGuards() []string {
	const public = "(github.event_name == 'schedule' && vars.NIGHTLY == 'on') || (github.event_name == 'workflow_dispatch' && !github.event.repository.private)"
	return []string{
		"if: ${{ " + public + " }}",
		"if: ${{ (" + public + ") && ",
		"if: ${{ always() && (" + public + ") }}",
	}
}

// weekly-hunt.yml repeats the week's flaky tests and fuzzes for longer than the nightly, and
// flake-hunt.yml is one test by hand, its inputs checked before the checkout.
//
// What it costs when this fails: the week's flaky tests are never repeated, or an input typed
// into the dispatch form runs as a script.
func TestTheFlakeHuntsRunAsTheySay(t *testing.T) {
	t.Parallel()
	weekly := readRepoFile(t, ".github/workflows/weekly-hunt.yml")
	for _, want := range []string{
		"- cron: '23 4 * * 0'\n", `.github/scripts/flaky.sh find "$GH_REPO" "$since"`,
		"os: [ubuntu-latest, macos-latest]\n", `.github/scripts/flaky.sh hunt "$PKG" "$TEST" 200`,
		"hatch fuzz -fuzztime 10m -grace 5m -jobs 4 ./...", `tee -a "$GITHUB_STEP_SUMMARY"`, `[ -z "$reds" ]`,
	} {
		if !strings.Contains(weekly, want) {
			t.Errorf("weekly-hunt.yml lacks %q", want)
		}
	}
	hand := readRepoFile(t, ".github/workflows/flake-hunt.yml")
	// when a run may cancel the one before it is TestEveryWorkflowCancelsASupersededRunButNeverMainsOrATags's
	if !strings.Contains(weekly, "\n  group: weekly-hunt-${{ github.ref }}\n") {
		t.Error("weekly-hunt.yml does not group its runs by ref")
	}
	// two hunts by hand on one ref are of different things, and neither may cancel the other
	for _, in := range []string{"test", "package", "count", "shards", "os", "race", "sha"} {
		if !regexp.MustCompile(`(?m)^  group: flake-hunt-.*\$\{\{ inputs\.` + in + ` \}\}`).MatchString(hand) {
			t.Errorf("flake-hunt.yml's group leaves out inputs.%s", in)
		}
	}
	on := hand[strings.Index(hand, "\non:\n"):strings.Index(hand, "\npermissions:")]
	for _, bad := range []string{"push:", "pull_request", "schedule:"} {
		if strings.Contains(on, bad) {
			t.Errorf("flake-hunt.yml starts on %q, not by hand alone", bad)
		}
	}
	if !strings.Contains(on, "options: [ubuntu-latest, macos-latest, windows-latest]\n") {
		t.Error("flake-hunt.yml's os is not a choice of the standard runners")
	}
	// the hunt's checks of its inputs are birdtable/ci's (go-flake-hunt.yml's plan job): this file
	// only passes them on
	jobs := hand[strings.Index(hand, "\njobs:\n"):]
	if !regexp.MustCompile(`(?m)^    uses: birdtable/ci/\.github/workflows/go-flake-hunt\.yml@[0-9a-f]{40} # main`).MatchString(jobs) {
		t.Error("flake-hunt.yml does not call go-flake-hunt.yml at a full sha")
	}
	for _, want := range []string{
		"packages: ${{ inputs.package }}", "count: ${{ inputs.count }}", "shards: ${{ inputs.shards }}",
		"race: ${{ inputs.race }}", "sha: ${{ inputs.sha }}",
		`systems: ${{ format('["{0}"]', inputs.os) }}`, `test: ${{ format('^{0}$', inputs.test) }}`,
	} {
		if !strings.Contains(jobs, want) {
			t.Errorf("flake-hunt.yml does not pass on %q", want)
		}
	}
}

// flaky runs .github/scripts/flaky.sh with the programs in bin ahead of the machine's, and stdin.
func flaky(t *testing.T, bin, stdin string, args ...string) (string, int) {
	t.Helper()
	if os.PathSeparator == '\\' {
		t.Skip("the hunt's script runs on the Linux and macOS runners alone") //nolint:forbidigo // tests.admission.5: the workflow runs the script nowhere else
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "..", ".github", "scripts", "flaky.sh"))
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "TMPDIR=" + bin}
	return isolate.Exec(t, bin, env, stdin, "bash", append([]string{script}, args...)...)
}

// stub writes an executable script called name into dir.
func stub(t *testing.T, dir, name, body string) {
	t.Helper()
	isolate.WriteProgram(t, filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755)
}

const flakyLog = "2026-01-02T03:04:05.1234567Z --- FAIL: TestA (0.01s)\r\n" +
	"2026-01-02T03:04:05.1234567Z     --- FAIL: TestA/sub (0.00s)\r\n" +
	"2026-01-02T03:04:05.1234567Z FAIL\r\n" +
	"2026-01-02T03:04:05.1234567Z FAIL\tgithub.com/birdtable/skein/internal/a\t1.2s\r\n" +
	"2026-01-02T03:04:05.1234567Z ok  \tgithub.com/birdtable/skein/internal/b\t0.1s\r\n" +
	"2026-01-02T03:04:05.1234567Z panic: test timed out after 20m0s\r\n" +
	"2026-01-02T03:04:05.1234567Z FAIL\tgithub.com/birdtable/skein/internal/c\t1200s\r\n" +
	"--- FAIL: TestX$(id) (0.00s)\nFAIL\tgithub.com/birdtable/skein/internal/d\t1s\n" +
	"--- FAIL: TestElsewhere (0.00s)\nFAIL\texample.com/other\t1s\n"

// The names are read out of a job's log, and nothing else of the log gets through.
//
// What it costs when this fails: the week's flaky test is missed, or a line a pull request printed
// reaches the hunt as a command.
func TestTheFlakyNamesComeFromAJobsLog(t *testing.T) {
	t.Parallel()
	out, code := flaky(t, isolate.TempDir(t), flakyLog, "names")
	want := "github.com/birdtable/skein/internal/a\tTestA\n" +
		"github.com/birdtable/skein/internal/c\t-\n"
	if code != 0 || strings.ReplaceAll(out, "\r", "") != want {
		t.Errorf("names: exit %d\n%q\nwant\n%q", code, out, want)
	}
}

// find reads the log of a job that failed and then passed on a rerun, and of no other.
//
// What it costs when this fails: a test that is simply broken is hunted as flaky, or a flaky one
// that passed on its rerun is never seen.
func TestTheFlakeHuntReadsOnlyJobsThatPassedOnARerun(t *testing.T) {
	t.Parallel()
	bin := isolate.TempDir(t)
	stub(t, bin, "gh", `case "$*" in
  "api --help") ;;
  *"/actions/runs?created="*) echo 7 ;;
  *"/actions/runs/7/jobs"*) printf '1\t1\tfailure\tflaked\n2\t2\tsuccess\tflaked\n3\t1\tfailure\tbroken\n4\t2\tfailure\tbroken\n' ;;
  *"/actions/jobs/1/logs") printf -- '--- FAIL: TestA (0.01s)\nFAIL\tgithub.com/birdtable/skein/internal/a\t1s\n' ;;
  *) echo "gh: unexpected $*" >&2; exit 1 ;;
esac
`)
	out, code := flaky(t, bin, "", "find", "acme/skein", "2026-01-01")
	if want := "github.com/birdtable/skein/internal/a\tTestA\n"; code != 0 || strings.ReplaceAll(out, "\r", "") != want {
		t.Errorf("find: exit %d\n%q\nwant\n%q", code, out, want)
	}
}

// hunt says each pass's failure rate, and says so when there is none to give.
//
// What it costs when this fails: a hunt that ran nothing, or died part way, reads as a test that
// never failed.
func TestTheFlakeHuntGivesARateOnlyForRunsThatFinished(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, goBody, want string
		code               int
	}{
		{"green", "echo ok", "plain: 0 of 3 failed", 0},
		{"two of three", "printf -- '--- FAIL: TestA (0.00s)\\n--- FAIL: TestA (0.00s)\\nFAIL\\n'; exit 1", "plain: FAILED 2 of 3", 1},
		{"a panic", "printf -- '--- FAIL: TestA (0.00s)\\npanic: boom\\n'; exit 2", "plain: FAILED and did not finish, no rate", 1},
		{"no such test", "echo 'ok  p 0.1s [no tests to run]'", "plain: no such test at this commit", 0},
	} {
		bin := isolate.TempDir(t)
		stub(t, bin, "go", c.goBody+"\n")
		out, code := flaky(t, bin, "", "hunt", "./p", "TestA", "3")
		if code != c.code || !strings.Contains(out, "./p TestA, "+c.want) {
			t.Errorf("%s: exit %d\n%s\nwant exit %d naming %q", c.name, code, out, c.code, c.want)
		}
	}
}
