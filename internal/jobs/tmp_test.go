package jobs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A heavy run gets a TMPDIR of its own, made under the short root, and
// once the run ends, killed mid-test among them, that folder is gone with
// the go-build and testkit folders the run left in it, a read-only one
// too; the TMPDIR skein job was given is untouched and set back.
//
// What it costs when this fails: every killed run leaves its build and test
// folders in the user temp folder, 14 GB of them on 25 Nov, and the disk
// fills.
func TestAKilledRunLeavesNoTempFolders(t *testing.T) {
	outer := isolate.TempDir(t)
	t.Setenv("TMPDIR", outer)
	root := isolate.TempDir(t)
	var seen string
	killed := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		seen = os.Getenv("TMPDIR")
		for _, d := range []string{"go-build123/b001", "testkit-456"} {
			if err := os.MkdirAll(filepath.Join(seen, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(seen, "testkit-456", "f"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(seen, "testkit-456"), 0o500); err != nil {
			t.Fatal(err)
		}
		return 128 + 9, nil // a kill -9 mid-test
	}
	code, err := Hold(context.Background(), killed, Run{Job: "heavy-test", Argv: []string{"make", "test"}, Root: root})
	if code != 137 || err != nil {
		t.Fatalf("exit %d, %v", code, err)
	}
	if !strings.HasPrefix(seen, filepath.Join(root, "skj-")) {
		t.Errorf("the run's TMPDIR was %s, not under %s", seen, root)
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Errorf("the run's TMPDIR is still there: %v", err)
	}
	for _, d := range []string{outer, root} {
		if left, _ := os.ReadDir(d); len(left) != 0 {
			t.Errorf("%s holds %v", d, left)
		}
	}
	if got := os.Getenv("TMPDIR"); got != outer {
		t.Errorf("TMPDIR is %s after the run, want %s", got, outer)
	}

	// no short root on this machine: the run's own folder is under the
	// TMPDIR given, and goes
	if _, err := Hold(context.Background(), killed, Run{Job: "heavy-test", Argv: []string{"make"}, Root: filepath.Join(root, "none")}); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(seen) != outer {
		t.Errorf("with no short root the run's TMPDIR was %s", seen)
	}
	if left, _ := os.ReadDir(outer); len(left) != 0 {
		t.Errorf("the user temp folder holds %v", left)
	}
}

// A run's TMPDIR is short enough that a tool's socket in it fits: tsx
// makes its IPC socket at <TMPDIR>/tsx-<uid>/<pid>.pipe, and a unix
// socket's path holds 103 bytes on macOS, where a longer one fails to bind
// with EINVAL. The TMPDIR skein job was given is left long, as an agent's
// scratch is, so only the run's own folder can make it fit.
//
// What it costs when this fails: tsx stops with EINVAL under skein job, and
// a fleet runs its Node gates outside the slot, past the load cap.
func TestARunsTMPDIRHoldsAToolsSocket(t *testing.T) {
	long := filepath.Join(isolate.TempDir(t), strings.Repeat("d", 60))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	var socket string
	tsx := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		socket = filepath.Join(os.Getenv("TMPDIR"), "tsx-4294967294", "4194304.pipe")
		return 0, nil
	}
	if _, err := Hold(context.Background(), tsx, Run{Job: "heavy-test", Argv: []string{"npx", "tsx", "gate.ts"}}); err != nil {
		t.Fatal(err)
	}
	if len(socket) > 103 {
		t.Errorf("a tool's socket in the run's TMPDIR is %d bytes, past the 103 a socket's path holds: %s", len(socket), socket)
	}
}

// A job's cores key reaches the run as SKEIN_CORES alone, and its env
// table as each value with ${SKEIN_CORES} and the caller's own variables
// read in, so a go job keeps GOMAXPROCS and -p by its configuration; each is
// set back once the run ends. A job with no cores key takes the session's
// SKEIN_CORES away from the run, so the run chooses.
//
// What it costs when this fails: skein sets a tool's variables the
// configuration never named (a Node gate's run is told go's limits), or a
// go job's run takes all the machine's cores, four go test runs together
// make a load of 60 on 15 cores, and the Engine's hooks miss their answer.
func TestAJobsCoresAndEnvReachItsRunAndAreSetBack(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("TMPDIR", isolate.TempDir(t))
	t.Setenv(kspec.EnvCores, "2") // the session's, as a start sets it
	var procs, flags, cores string
	var hasProcs, hasCores bool
	look := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		procs, hasProcs = os.LookupEnv("GOMAXPROCS")
		flags = os.Getenv("GOFLAGS")
		cores, hasCores = os.LookupEnv(kspec.EnvCores)
		return 0, nil
	}
	if _, err := Hold(context.Background(), look, Run{Job: "tiers", Argv: []string{"npm", "run", "gates"}, Cores: 4}); err != nil {
		t.Fatal(err)
	}
	if hasProcs || flags != "-mod=mod" || cores != "4" {
		t.Errorf("a job with cores and no env: the run saw GOMAXPROCS=%q (set: %v) GOFLAGS=%q SKEIN_CORES=%q, want SKEIN_CORES=4 alone", procs, hasProcs, flags, cores)
	}
	env := map[string]string{"GOMAXPROCS": "${SKEIN_CORES}", "GOFLAGS": "${GOFLAGS} -p=${SKEIN_CORES}"}
	if _, err := Hold(context.Background(), look, Run{Job: "tests", Argv: []string{"go", "test"}, Cores: 4, Env: env}); err != nil {
		t.Fatal(err)
	}
	if procs != "4" || flags != "-mod=mod -p=4" || cores != "4" {
		t.Errorf("a job with env: the run saw GOMAXPROCS=%q GOFLAGS=%q SKEIN_CORES=%q, want 4, \"-mod=mod -p=4\" and 4", procs, flags, cores)
	}
	if _, set := os.LookupEnv("GOMAXPROCS"); set || os.Getenv("GOFLAGS") != "-mod=mod" || os.Getenv(kspec.EnvCores) != "2" {
		t.Errorf("after the run GOMAXPROCS is set: %v, GOFLAGS %q, SKEIN_CORES %q", set, os.Getenv("GOFLAGS"), os.Getenv(kspec.EnvCores))
	}
	if _, err := Hold(context.Background(), look, Run{Job: "tests", Argv: []string{"go", "test"}}); err != nil {
		t.Fatal(err)
	}
	if hasProcs || flags != "-mod=mod" || hasCores {
		t.Errorf("a job with no cores: the run saw GOMAXPROCS=%q GOFLAGS=%q, and SKEIN_CORES %q (set: %v), want none: the run's own choice", procs, flags, cores, hasCores)
	}
	if os.Getenv(kspec.EnvCores) != "2" {
		t.Errorf("after a job with no cores SKEIN_CORES is %q, want the session's 2 back", os.Getenv(kspec.EnvCores))
	}
}

// expand reads ${NAME} alone: a bare $ and an unclosed ${ stay as typed.
func TestAJobsEnvExpandsOnlyBracedNames(t *testing.T) {
	t.Parallel()
	get := map[string]string{"SKEIN_CORES": "3", "HOME": "/home/acme"}
	for in, want := range map[string]string{
		"${SKEIN_CORES}":        "3",
		"-p=${SKEIN_CORES} -v":  "-p=3 -v",
		"${HOME}/x ${UNSET}y":   "/home/acme/x y",
		"$SKEIN_CORES $$ cost$": "$SKEIN_CORES $$ cost$",
		"a ${SKEIN_CORES":       "a ${SKEIN_CORES",
	} {
		if got := expand(in, func(k string) string { return get[k] }); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}
