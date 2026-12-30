package jobs

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// giveTemp makes dir the temp folder this process was given, by every
// variable a system reads one from.
func giveTemp(t *testing.T, dir string) {
	t.Helper()
	vars, err := proc.TempEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range vars {
		name, val, _ := strings.Cut(kv, "=")
		t.Setenv(name, val)
	}
}

// tempVars are the names a system's programs read their temp folder by, as
// go-proc lists them.
func tempVars(t *testing.T) []string {
	t.Helper()
	vars, err := proc.TempEnv(proc.NeutralDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, kv := range vars {
		vars[i], _, _ = strings.Cut(kv, "=")
	}
	return vars
}

// tempNow is the temp folder this process is given now.
func tempNow(t *testing.T) string {
	t.Helper()
	return os.Getenv(tempVars(t)[0])
}

// A heavy run gets a TMPDIR of its own, made under the short root, and
// once the run ends, killed mid-test among them, that folder is gone with
// the go-build and testkit folders the run left in it, a read-only one
// too; the TMPDIR skein job was given is untouched and set back.
//
// What it costs when this fails: every killed run leaves its build and test
// folders in the user temp folder, 14 GB of them on 25 Nov, and the disk
// fills.
func TestAKilledRunLeavesNoTempFolders(t *testing.T) { //nolint:paralleltest // serial: giveTemp sets this process's temp folder with t.Setenv
	outer := isolate.TempDir(t)
	giveTemp(t, outer)
	root := isolate.TempDir(t)
	var seen string
	killed := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		seen = tempNow(t)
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
	if got := tempNow(t); got != outer {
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

// A run's temp folder is where a tool's socket fits: tsx makes its IPC
// socket at <TMPDIR>/tsx-<uid>/<pid>.pipe, and one past the system's limit
// on a socket's address fails to bind with EINVAL. The temp folder skein job
// was given is long, as an agent's scratch is, so the run's is in the folder
// go-files' ShortTemp gives for that much room, and the tool's path takes no
// more than the room asked for.
//
// What it costs when this fails: tsx stops with EINVAL under skein job, and
// a fleet runs its Node gates outside the slot, past the load cap.
func TestARunsTMPDIRHoldsAToolsSocket(t *testing.T) { //nolint:paralleltest // serial: giveTemp sets this process's temp folder with t.Setenv
	long := filepath.Join(isolate.TempDir(t), strings.Repeat("d", 60))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	giveTemp(t, long)
	root, err := appdirs.ShortTemp(names.Tool, runRoom)
	if err != nil {
		t.Fatal(err)
	}
	var socket string
	tsx := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		socket = filepath.Join(tempNow(t), "tsx-4294967294", "4194304.pipe")
		return 0, nil
	}
	if _, err := Hold(context.Background(), tsx, Run{Job: "heavy-test", Argv: []string{"npx", "tsx", "gate.ts"}}); err != nil {
		t.Fatal(err)
	}
	below, err := filepath.Rel(root, socket)
	if err != nil || !filepath.IsLocal(below) || len(below) > runRoom {
		t.Errorf("a tool's socket is at %s, want it below %s by %d bytes at most: %v", socket, root, runRoom, err)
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
	giveTemp(t, isolate.TempDir(t))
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
	get := map[string]string{"SKEIN_CORES": "3", "DIR": "/box/acme"}
	for in, want := range map[string]string{
		"${SKEIN_CORES}":        "3",
		"-p=${SKEIN_CORES} -v":  "-p=3 -v",
		"${DIR}/x ${UNSET}y":    "/box/acme/x y",
		"$SKEIN_CORES $$ cost$": "$SKEIN_CORES $$ cost$",
		"a ${SKEIN_CORES":       "a ${SKEIN_CORES",
	} {
		if got := expand(in, func(k string) string { return get[k] }); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

// A run's temp root is this account's short folder for skein, asked for with
// the room a run's folder and a tool's socket need, and the temp folder the
// process was given where that is refused, which is said with its reason.
//
// What it costs when this fails: skein job runs nothing on a machine whose
// temp folder go-files refuses, or a tool's socket there fails to bind and
// nothing says why.
func TestARunsTempRootIsTheShortFolderElseTheOneGiven(t *testing.T) {
	t.Parallel()
	given := func() string { return "the-temp-folder-given" }
	var out strings.Builder
	var app string
	var room int
	short := func(a string, r int, _ ...trust.Who) (string, error) {
		app, room = a, r
		return "the-short-folder", nil
	}
	if got := tempRoot(short, given, &out); got != "the-short-folder" || out.Len() != 0 {
		t.Errorf("the root is %s, said %q, want the short folder and nothing said", got, out.String())
	}
	if need := len("skj-4294967295/tsx-4294967294/4194304.pipe"); app != names.Tool || room < need {
		t.Errorf("asked for %s's folder with room for %d bytes, want %s's and %d at least", app, room, names.Tool, need)
	}
	refused := func(string, int, ...trust.Who) (string, error) { return "", errors.New("mounted nosuid") }
	if got := tempRoot(refused, given, &out); got != given() {
		t.Errorf("with the short folder refused the root is %s, want the temp folder given", got)
	}
	if said := out.String(); !strings.Contains(said, given()) || !strings.Contains(said, "mounted nosuid") {
		t.Errorf("with the short folder refused it said %q, want the folder used and the reason", said)
	}
	if got := tempRoot(refused, given, nil); got != given() {
		t.Errorf("with nothing to write to the root is %s", got)
	}
}

// A run is given its own folder by every variable a program reads for its
// temp folder, TMPDIR, TMP and TEMP, and each is put back once the run
// ends: one that was set to what it was, one that was not set to unset.
//
// What it costs when this fails: a program that reads TEMP alone writes its
// build and test folders where no run's end removes them, or the command
// after the run inherits a temp folder that is gone.
func TestARunsTempFolderIsNamedByEveryVariableAndPutBack(t *testing.T) { //nolint:paralleltest // serial: giveTemp sets this process's temp folder with t.Setenv
	outer := isolate.TempDir(t)
	giveTemp(t, outer)
	vars := tempVars(t)
	set, unset := vars[:len(vars)-1], vars[len(vars)-1]
	if err := os.Unsetenv(unset); err != nil { // giveTemp puts it back when the test ends
		t.Fatal(err)
	}
	seen := map[string]string{}
	run := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		for _, k := range vars {
			seen[k] = os.Getenv(k)
		}
		return 0, nil
	}
	if _, err := Hold(context.Background(), run, Run{Job: "heavy-test", Argv: []string{"make"}, Root: isolate.TempDir(t)}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 {
		t.Fatalf("the run read %d variables, want 3", len(seen))
	}
	for k, v := range seen {
		if v == "" || v == outer || v != seen[vars[0]] {
			t.Errorf("the run's %s was %q, want the run's own folder %q", k, v, seen[vars[0]])
		}
	}
	for _, k := range set {
		if got := os.Getenv(k); got != outer {
			t.Errorf("%s is %q after the run, want %q", k, got, outer)
		}
	}
	if got, had := os.LookupEnv(unset); had {
		t.Errorf("%s, unset before the run, is %q after it", unset, got)
	}
}

// A job's env table changes nothing skein job sets for a run, by whichever name
// and in whichever case: the run keeps its own temp folder, cores and slot, the
// rest of the table holds, and what the caller had is put back. Each such line
// is named for doctor and check, and no other is.
//
// What it costs when this fails: a run's build and test folders pile up in a
// folder no run's end removes, a job takes more cores than its slot has, or a
// person's line does nothing and nobody says so.
func TestARunKeepsWhatSkeinJobSetsOverTheJobsEnvTable(t *testing.T) { //nolint:paralleltest // serial: giveTemp sets this process's temp folder with t.Setenv
	outer, table := isolate.TempDir(t), isolate.TempDir(t)
	giveTemp(t, outer)
	own, err := ownNames(outer)
	if err != nil {
		t.Fatal(err)
	}
	env, seen := map[string]string{"KEPT": "x"}, map[string]string{}
	for _, k := range own {
		env[k], env[strings.ToLower(k)], env[k[:1]+strings.ToLower(k[1:])] = table, table, table
	}
	run := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		for k := range env {
			seen[k] = os.Getenv(k)
		}
		for _, k := range own {
			seen[k] = os.Getenv(k)
		}
		return 0, nil
	}
	if _, err := Hold(context.Background(), run, Run{Job: "tests", Argv: []string{"make"}, Root: isolate.TempDir(t), Cores: 3, Env: env}); err != nil {
		t.Fatal(err)
	}
	for k, v := range seen {
		if v == table {
			t.Errorf("the table's %s reached the run", k)
		}
	}
	if seen["KEPT"] != "x" || seen[kspec.EnvCores] != "3" {
		t.Errorf("the run's KEPT was %q and its cores %q, want x and 3", seen["KEPT"], seen[kspec.EnvCores])
	}
	for _, k := range own[:len(own)-2] { // the temp names, before the cores and the slot
		if seen[k] == "" || seen[k] == outer {
			t.Errorf("the run's %s was %q, want a folder of the run's own", k, seen[k])
		}
		if got := os.Getenv(k); got != outer {
			t.Errorf("%s is %q after the run, want %q", k, got, outer)
		}
	}
	lines := IgnoredEnv(map[string]roster.Job{"tests": {Env: env}, "lint": {Env: map[string]string{"KEPT": "x"}}, "build": {}})
	if len(lines) != len(env)-1 {
		t.Errorf("%d names set beside KEPT and %d lines: %q", len(env)-1, len(lines), lines)
	}
	all := strings.Join(lines, "\n")
	for k := range env {
		if named := strings.Contains(all, "jobs.tests.env: "+k+" is ignored"); named != (k != "KEPT") {
			t.Errorf("%s named %v in:\n%s", k, named, all)
		}
	}
}

// A run that holds a slot is told which by SKEIN_JOB, its job, the slot and the
// skein job that holds it, and one that holds none has none, the caller's own
// taken away; each is put back once the run ends.
//
// What it costs when this fails: a skein job started inside a held run can't
// say it waits behind its own wrapper, or a quick run's is told it is inside a
// slot it does not hold.
func TestAHeldRunIsToldItsSlotAndAnyOtherNone(t *testing.T) {
	giveTemp(t, isolate.TempDir(t))
	t.Setenv(kspec.EnvJob, "push/0/1") // the caller's own, a run it is inside
	var mark string
	var set bool
	look := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		mark, set = os.LookupEnv(kspec.EnvJob)
		return 0, nil
	}
	s := spec(isolate.TempDir(t), 2, "builder-1", 0)
	s.Holder.Job = "check"
	h, err := Acquire(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Release() }()
	if _, err := Hold(context.Background(), look, Run{Job: "check", Argv: []string{"npm", "test"}, Held: h}); err != nil {
		t.Fatal(err)
	}
	if want := slotMark("check", h.Slot, os.Getpid()); mark != want {
		t.Errorf("a held run was told %q, want %q", mark, want)
	}
	if _, err := Hold(context.Background(), look, Run{Job: "check", Argv: []string{"npm", "test"}}); err != nil {
		t.Fatal(err)
	}
	if set {
		t.Errorf("a run that holds no slot was told %q", mark)
	}
	if got := os.Getenv(kspec.EnvJob); got != "push/0/1" {
		t.Errorf("after the runs SKEIN_JOB is %q, want the caller's back", got)
	}
}
