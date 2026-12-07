package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// onlyTheFake fails t before anything runs unless launchctl is the fake
// newProject placed: a test
// pointed at the machine's launchctl would load a job into the person's
// own launchd (R8). Off macOS it skips t: go-proc/service drives
// the system it runs on, and launchctl is macOS's.
func onlyTheFake(t *testing.T) {
	t.Helper()
	if goruntime.GOOS != "darwin" { //nolint:forbidigo // go-proc/service drives the system it runs on, and launchctl is macOS's
		t.Skip("go-proc/service drives launchctl on macOS only") //nolint:forbidigo // as above
	}
	if got := os.Getenv("SKEIN_LAUNCHCTL"); got == "" || got != placedLaunchctl {
		t.Fatalf("launchctl is %q, not the fake %q: a test never runs the machine's", got, placedLaunchctl)
	}
	// the plist goes to ~/Library/LaunchAgents, the one folder
	// go-proc/service writes it to: a home of the test's own
	t.Setenv("HOME", t.TempDir())
}

// runsAs makes bin the skein this process runs as, with the Engine's
// program beside it, as a release puts the two.
func runsAs(t *testing.T, bin string) {
	t.Helper()
	swap(t, &skeinPath, func() string { return bin })
	if err := os.WriteFile(engine.Beside(bin), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// launchctlCalls is every call the fake launchctl was given, in order.
func launchctlCalls(t *testing.T) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "calls.log"))
	var out []string
	for l := range strings.Lines(string(b)) {
		out = append(out, strings.Fields(l)[0])
	}
	return out
}

// loadedJob sets the fake's job for label: loaded from path, running as pid.
func loadedJob(t *testing.T, label, path string, pid int) {
	t.Helper()
	jobs := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs")
	if err := os.MkdirAll(jobs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobs, label), fmt.Appendf(nil, "%s\n%d\n", path, pid), 0o600); err != nil {
		t.Fatal(err)
	}
}

// plistHas fails t for each of want the plist at path lacks, and for the
// shell's AWS_PROFILE, which it never carries.
func plistHas(t *testing.T, path string, want ...string) {
	t.Helper()
	pl, err := os.ReadFile(path)
	for _, w := range want {
		if err != nil || !strings.Contains(string(pl), w) {
			t.Errorf("the plist lacks %q: %v\n%s", w, err, pl)
		}
	}
	if strings.Contains(string(pl), "AWS_PROFILE") {
		t.Error("the plist carries the shell's AWS_PROFILE")
	}
}

// handed is the fleets the Engine's list holds in the test's state folder.
func handed(t *testing.T) []spec.Fleet {
	t.Helper()
	got, err := worker.Read(worker.ListFile(envDirs(t).State))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// up --apply --watch hands its fleet to the Engine and writes the Engine's
// one launchd agent, the skein-engine beside the installed skein, with this shell's
// PATH and HOME, loads it and returns; again, unchanged, it touches
// nothing; a plist that changed is booted out and loaded again; a binary
// newer than the running watch runs the Engine again; the project's own
// unit from before the Engine is removed, and the Engine's label loaded
// from a hand-made plist elsewhere is booted out first. down takes the
// fleet back, and with the last one the Engine and its plist, and doctor
// says when the fleet is not handed over or the Engine does not run.
//
// What it costs when this fails: after a reboot no watch runs, so nothing
// wakes an agent on a message or restarts one, until a person starts it by
// hand; or two watches run for one project; or make install leaves the old
// binary watching.
func TestUpWatchLoadsItsLaunchdAgent(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	runsAs(t, bin)
	// a tmux and a claude of the test's own, found before the host's, so
	// the PATH is the same on every machine (/usr/bin holds tmux on Linux)
	tools := t.TempDir()
	for _, name := range []string{"tmux", "claude"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "/opt/node/bin:"+tools+":/usr/bin:/bin")
	t.Setenv("AWS_PROFILE", "a-profile")
	if os.Getenv("TMPDIR") == "" { // the test's own, as testkit.Main gives it
		t.Fatal("the test has no TMPDIR, which this shell's unit must not carry")
	}
	dryRun(t, false)
	plist, _ := launchd().UnitFile("dev.skein.engine")
	up := func(want ...string) string {
		t.Helper()
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
		if code != 0 {
			t.Fatalf("up --apply --watch: exit %d\n%s", code, out)
		}
		flat := strings.Join(strings.Fields(out), " ")
		for _, w := range want {
			if !strings.Contains(flat, w) {
				t.Errorf("up --apply --watch lacks %q:\n%s", w, out)
			}
		}
		return out
	}

	if w := watchWarnings(context.Background(), envDirs(t), p.file); len(w) != 1 || !strings.Contains(w[0], "acme is not handed to the Engine") {
		t.Errorf("doctor, nothing handed: %v", w)
	}
	up("hand acme to the Engine", "write", "load dev.skein.engine", "runs in the Engine's worker under launchd")
	st := envDirs(t).State
	home, _ := os.UserHomeDir()
	plistHas(t, plist, "<string>dev.skein.engine</string>", "<string>"+engine.Beside(bin)+"</string>\n\t</array>",
		"<key>SuccessfulExit</key>", "<key>ThrottleInterval</key>",
		"<key>StandardErrorPath</key>\n\t<string>"+filepath.Join(st, "engine", "engine.log")+"</string>",
		"<key>HOME</key>\n\t\t<string>"+home+"</string>", "<key>PATH</key>\n\t\t<string>"+filepath.Dir(bin)+":/usr/bin:")
	// no TMPDIR of the shell that ran up, an agent's own among them, which
	// prune may empty: launchd's own is the Engine's
	if b, err := os.ReadFile(plist); err != nil || strings.Contains(string(b), "<key>TMPDIR</key>") {
		t.Errorf("the Engine's unit carries the caller's TMPDIR (%v):\n%s", err, b)
	}
	if got := strings.Join(launchctlCalls(t), " "); got != "print print print print bootstrap print" {
		t.Errorf("launchctl calls: %s", got)
	}
	if got := handed(t); len(got) != 1 || got[0].Name != "acme" || got[0].File != realOf(t, p.file) ||
		!strings.HasPrefix(got[0].Env["PATH"], filepath.Dir(bin)+":"+tools+":/opt/node/bin:/usr/bin:/bin:") || got[0].Env["HOME"] != home {
		t.Errorf("the Engine's list: %v", got)
	}

	// Loaded, unchanged, its watch running on this binary: nothing.
	lockFile, _ := projectFile(envDirs(t), "acme", "watch.lock")
	lock, _, err := plan.LockWatch(t.Context(), lockFile, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release() //nolint:errcheck // the test's own
	if out := up("dev.skein.engine is loaded and runs, unchanged"); strings.Contains(out, "load ") || strings.Contains(out, "kickstart") || strings.Contains(out, "hand acme") {
		t.Errorf("an unchanged Engine was touched:\n%s", out)
	}
	if w := watchWarnings(context.Background(), envDirs(t), p.file); !onlyLoginItem(w) {
		t.Errorf("doctor, handed and running: %v", w)
	}

	// make install: the binary is newer than the watch.
	_ = lock.Release()
	older, _, err := plan.LockWatch(t.Context(), lockFile, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer older.Release() //nolint:errcheck // the test's own
	up("kickstart dev.skein.engine the binary is newer than the watch it runs")

	// A new PATH is the fleet's own: handed again, and the Engine's
	// plist, which carries no fleet's, left as it is.
	t.Setenv("PATH", "/opt/node2/bin:/usr/bin:/bin")
	before := len(launchctlCalls(t))
	up("hand acme to the Engine")
	if got := handed(t); len(got) != 1 || !strings.Contains(got[0].Env["PATH"], "/opt/node2/bin") {
		t.Errorf("the fleet's new PATH: %v", got)
	}
	if got := strings.Join(launchctlCalls(t)[before:], " "); strings.Contains(got, "bootout") || strings.Contains(got, "bootstrap") {
		t.Errorf("a fleet's new PATH moved the Engine: %s", got)
	}

	// The project's own unit from before the Engine, loaded and not
	// running, and the Engine's label loaded from a hand-made plist.
	old := filepath.Join(st, "acme", "dev.skein.acme.plist")
	loadedJob(t, "dev.skein.acme", old, 0)
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "dev.skein.acme is acme's own unit from before the Engine") {
		t.Errorf("doctor, the unit from before the Engine: %s", w)
	}
	elsewhere := filepath.Join(st, "dev.skein.engine.plist")
	loadedJob(t, "dev.skein.engine", elsewhere, 0)
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "the Engine does not run, so neither does acme's watch") {
		t.Errorf("doctor, the Engine not running: %s", w)
	}
	up("remove dev.skein.acme acme's own unit from before the Engine", "unload dev.skein.engine loaded from "+elsewhere+": one Engine per user", "load dev.skein.engine")
	if j, _ := launchd().State(context.Background(), "dev.skein.acme"); j.Installed {
		t.Error("up left the unit from before the Engine loaded")
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.engine"); j.Path != plist {
		t.Errorf("loaded from %s, not %s", j.Path, plist)
	}

	// down with another fleet handed over: acme is taken off, and the
	// Engine stays for the other. No watch holds the lock now, as this
	// process holds it above and down would end its holder.
	_ = older.Release()
	if _, err := worker.Hand(t.Context(), worker.ListFile(st), spec.Fleet{Name: "tidy", File: "/srv/tidy/skein.toml"}); err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), "would take acme off the Engine") ||
		strings.Contains(out, "would unload") || len(handed(t)) != 2 {
		t.Fatalf("down, dry: exit %d\n%s", code, out)
	}
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || !exists(plist) {
		t.Fatalf("down, tidy still handed: exit %d\n%s", code, out)
	}
	if got := handed(t); len(got) != 1 || got[0].Name != "tidy" {
		t.Errorf("the Engine's list after down: %v", got)
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.engine"); !j.Installed {
		t.Error("down booted the Engine out while another fleet is handed to it")
	}

	// down of the last fleet: the Engine and its plist go too.
	up("hand acme to the Engine")
	if _, err := worker.Take(t.Context(), worker.ListFile(st), "tidy"); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || exists(plist) ||
		!strings.Contains(strings.Join(strings.Fields(out), " "), "unload dev.skein.engine no fleet is left for it") {
		t.Fatalf("down, the last fleet: exit %d\n%s", code, out)
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.engine"); j.Installed {
		t.Error("down left the Engine loaded with no fleet")
	}
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || !strings.Contains(out, "acme is not handed to the Engine") {
		t.Errorf("down again: exit %d\n%s", code, out)
	}
}

// setup hands its roster's fleet, whose own watch unit from before the
// Engine it finds, to the Engine, removes the unit and loads the Engine;
// its dry run says each and does none. The unit is as an older skein wrote
// it, running up --apply --watch --foreground, which this skein refuses.
// Another project's unit is left, and said with the line that moves it
// from that fleet's own shell.
//
// What it costs when this fails: an upgraded machine runs a fleet's watch
// twice, once in its old unit and once in the Engine; or keeps the old
// unit, which ends at every start on the flag skein no longer takes, so
// launchd starts it again and again; or moves another fleet onto this
// shell's config home and tmux.
func TestSetupMovesTheUnitsFromBeforeTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps launchdHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	dryRun(t, false)
	for _, label := range []string{"dev.skein.acme", "dev.skein.stray"} {
		path, _ := launchd().UnitFile(label)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		body := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + bin + `</string>
		<string>up</string>
		<string>--apply</string>
		<string>--watch</string>
		<string>--foreground</string>
		<string>--file</string>
		<string>` + p.file + `</string>
	</array>
	<key>KeepAlive</key>
	<true/>
</dict>
</plist>
`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		loadedJob(t, label, path, 41)
	}
	acmeUnit, _ := launchd().UnitFile("dev.skein.acme")
	engine, _ := launchd().UnitFile("dev.skein.engine")

	dryRun(t, true)
	out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	for _, w := range []string{"would hand acme to the Engine", "would remove dev.skein.acme acme's own unit from before the Engine", "would load dev.skein.engine",
		"dev.skein.stray is stray's own unit from before the Engine: skein up --apply --watch in that fleet's folder hands it to the Engine and removes it"} {
		if !strings.Contains(flat, w) {
			t.Errorf("setup's dry run lacks %q:\n%s", w, out)
		}
	}
	if len(handed(t)) != 0 || !exists(acmeUnit) || exists(engine) {
		t.Fatalf("the dry run changed something:\n%s", out)
	}
	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	if got := handed(t); len(got) != 1 || got[0].Name != "acme" || exists(acmeUnit) || !exists(engine) {
		t.Fatalf("setup: list %v, old unit there %v, the Engine's %v\n%s", got, exists(acmeUnit), exists(engine), out)
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.stray"); !j.Installed {
		t.Error("setup removed another project's unit")
	}
	if got := handed(t); got[0].Env["PATH"] == "" {
		t.Errorf("the fleet was handed with no environment: %v", got)
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.engine"); !j.Installed {
		t.Error("setup did not load the Engine")
	}
}

// setup moves an Engine unit that runs skein's engine run to the Engine's
// program beside skein, written again and loaded again; doctor names such a
// unit with setup's line until it is moved; setup's dry run says the move
// and changes nothing, and a unit that runs it already is left alone.
// Where skein-engine is not beside skein, as after go install, setup says
// so by name and leaves the unit as it is, and up --apply --watch is
// refused by name before it hands anything over.
//
// What it costs when this fails: an upgraded machine's login unit runs
// skein engine run, which skein no longer has, and ends at every start, so
// no fleet's watch runs and nothing says why; or a unit is pointed at a
// program that is not there and dies at every login.
func TestSetupMovesTheEnginesUnitToItsProgram(t *testing.T) { //nolint:paralleltest // serial: it swaps launchdHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	st := envDirs(t).State
	old := spec.ServiceUnit{Label: "dev.skein.engine", Skein: bin, Dir: filepath.Join(st, "engine"), Log: filepath.Join(st, "engine", "engine.log"),
		Args: []string{"engine", "run"}, Env: map[string]string{"HOME": os.Getenv("HOME")}}
	if err := launchd().Install(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	plist, _ := launchd().UnitFile("dev.skein.engine")
	program := engine.Beside(bin)
	if _, err := worker.At(st).Hand(t.Context(), spec.Fleet{Name: "acme", File: p.file}); err != nil {
		t.Fatal(err)
	}
	unmoved := "dev.skein.engine runs " + resolved(bin) + ", the installed skein, as engine run did, which skein no longer has"
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); !strings.Contains(w, unmoved) || !strings.Contains(w, "skein setup --apply moves it to "+resolved(program)) {
		t.Errorf("doctor does not name the unit that runs engine run with setup's line:\n%s", w)
	}

	dryRun(t, true)
	out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	if flat := strings.Join(strings.Fields(out), " "); !strings.Contains(flat, "would write "+plist+" runs "+program+", the Engine's program beside skein") {
		t.Errorf("setup's dry run does not say the move:\n%s", out)
	}
	plistHas(t, plist, "<string>"+bin+"</string>\n\t\t<string>engine</string>\n\t\t<string>run</string>")

	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	plistHas(t, plist, "<string>"+program+"</string>\n\t</array>")
	if b, _ := os.ReadFile(plist); strings.Contains(string(b), "<string>run</string>") {
		t.Errorf("setup left the Engine's unit running engine run:\n%s\n%s", b, out)
	}
	if j, _ := launchd().State(t.Context(), "dev.skein.engine"); !j.Installed {
		t.Error("setup did not load the Engine's unit again")
	}
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); strings.Contains(w, "as engine run did") {
		t.Errorf("doctor still names the moved unit:\n%s", w)
	}
	if _, err := worker.At(st).Take(t.Context(), "acme"); err != nil {
		t.Fatal(err)
	}
	calls := len(launchctlCalls(t))
	if out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) }); strings.Contains(out, "dev.skein.engine") && strings.Contains(out, "write") {
		t.Errorf("setup moved a unit that runs skein-engine already:\n%s", out)
	}
	if got := launchctlCalls(t)[calls:]; slices.Contains(got, "bootstrap") {
		t.Errorf("setup loaded an unchanged Engine unit again: %v", got)
	}

	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	moved, _ := os.ReadFile(plist)
	out, _ = capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	if !strings.Contains(flat, "skein-engine is not at "+program+", beside this skein") || !strings.Contains(flat, "go install gives skein alone") ||
		!strings.Contains(flat, "dev.skein.engine is left as it is") {
		t.Errorf("setup with no skein-engine beside skein:\n%s", out)
	}
	if b, _ := os.ReadFile(plist); string(b) != string(moved) {
		t.Errorf("setup changed the Engine's unit with no skein-engine to run:\n%s", b)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if flat := strings.Join(strings.Fields(out), " "); code != ending.Code(ending.NotReady) || !strings.Contains(flat, "skein-engine is not at "+program) || len(handed(t)) != 0 {
		t.Errorf("up --apply --watch with no skein-engine: exit %d, the list %v\n%s", code, handed(t), out)
	}
	dryRun(t, true)
	if out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); !strings.Contains(strings.Join(strings.Fields(out), " "), "--apply would refuse: the Engine's program is not beside skein: skein-engine is not at "+program) {
		t.Errorf("up --watch's dry run with no skein-engine:\n%s", out)
	}
}

// setup writes machine.toml's [engine] into the Engine's unit: the pause,
// and with restart off no start again, said in the plan; a machine.toml
// that goes back moves the unit back.
//
// What it costs when this fails: the owner's say never reaches the unit the
// service manager reads.
func TestSetupWritesTheMachinesRestartIntoTheUnit(t *testing.T) { //nolint:paralleltest // serial: it swaps launchdHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	file, err := machine.ConfigPath(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	st := envDirs(t).State
	old := spec.ServiceUnit{Label: "dev.skein.engine", Skein: engine.Beside(bin), Dir: filepath.Join(st, "engine"),
		Log: filepath.Join(st, "engine", "engine.log"), Args: []string{}}
	if err := launchd().Install(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	plist, _ := launchd().UnitFile("dev.skein.engine")
	setup := func(toml string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
		out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
		return strings.Join(strings.Fields(out), " ")
	}

	dryRun(t, false)
	setup("[engine]\nrestart_pause = \"5m\"\n")
	plistHas(t, plist, "<key>SuccessfulExit</key>", "<key>ThrottleInterval</key>\n\t<integer>300</integer>")
	if out := setup("[engine]\nrestart = \"off\"\n"); !strings.Contains(out, "not again if it dies: engine.restart is off") {
		t.Errorf("setup does not say the restart is off:\n%s", out)
	}
	if b, _ := os.ReadFile(plist); strings.Contains(string(b), "KeepAlive") || !strings.Contains(string(b), "RunAtLoad") {
		t.Errorf("engine.restart off:\n%s", b)
	}
	setup("")
	plistHas(t, plist, "<key>SuccessfulExit</key>", "<key>ThrottleInterval</key>\n\t<integer>60</integer>")
}

// up --apply --watch starts no watch in its own process: a flag the
// worker's rounds can't carry is refused with --watch; where no login
// service runs the Engine, the
// fleet is handed to its list, a dry run and --apply name skein-engine, no
// watch lock is taken, and down takes the fleet back.
//
// What it costs when this fails: a terminal's up runs a second watch
// beside the Engine's worker, or a fleet handed over where no login service
// runs can't be taken back.
func TestUpStartsNoWatchOfItsOwn(t *testing.T) { //nolint:paralleltest // serial: it swaps launchdHere and takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	// no login service, for the whole case: an up that went wrong reaches
	// the Engine's list, never the machine's launchctl
	swap(t, &launchdHere, false)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	runsAs(t, bin)
	dryRun(t, false)
	for _, o := range []PlanOptions{{PastLimit: true}, {Account: "work"}} {
		o.File, o.Watch = p.file, true
		out, code := capture(t, func() int { return Up(envDirs(t), o) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, "the Engine's worker takes no flags") {
			t.Errorf("%s with --watch, exit %d:\n%s", watchFlag(o), code, out)
		}
	}

	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if !strings.Contains(out, "no login service runs here") || !strings.Contains(out, engine.Beside(bin)+" in a terminal") || len(handed(t)) != 0 {
		t.Errorf("the dry run where no login service runs: listed %v\n%s", handed(t), out)
	}
	dryRun(t, false)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if got := handed(t); code != 0 || len(got) != 1 || got[0].Name != "acme" || !strings.Contains(strings.Join(strings.Fields(out), " "), engine.Beside(bin)+" in a terminal runs every fleet handed to it") {
		t.Errorf("up --apply --watch where no login service runs, exit %d, listed %v:\n%s", code, got, out)
	}
	if _, held := watching(envDirs(t), "acme"); held {
		t.Error("up --apply --watch took the watch lock: it ran a watch")
	}
	dryRun(t, true)
	if out, _ := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); !strings.Contains(out, "acme off the Engine") || !strings.Contains(out, "dry run, nothing taken off") || len(handed(t)) != 1 {
		t.Errorf("down's dry run: listed %v\n%s", handed(t), out)
	}
	dryRun(t, false)
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || len(handed(t)) != 0 {
		t.Errorf("down --apply, exit %d, listed %v:\n%s", code, handed(t), out)
	}
}

// onlyLoginItem is whether doctor's words are the one line that the
// Engine runs the fleet's watch and starts at login.
func onlyLoginItem(w []string) bool {
	return len(w) == 1 && strings.Contains(w[0], "Engine is a login item")
}

// up --apply --watch from a binary that is not the installed skein
// refuses to write or load the watch, naming the installed skein and the
// flag, and its dry run says so first; with --watch-binary=this it loads
// it, and says so as an attention line, and doctor then names the plist
// that runs another binary than the installed skein. Another value of the
// flag is refused.
//
// What it costs when this fails: a candidate's up --apply --watch has
// launchd run the candidate for the fleet's watch, every login and after
// every crash, until the installed skein loads it again; deleted, the
// watch fails.
func TestACandidateRefusesToLoadTheWatch(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	dirs := map[string]string{"installed": realOf(t, t.TempDir()), "candidate": realOf(t, t.TempDir())} // /var is /private/var on a Mac
	for _, d := range dirs {
		if err := os.WriteFile(filepath.Join(d, "skein"), []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
			t.Fatal(err)
		}
	}
	installed, candidate := filepath.Join(dirs["installed"], "skein"), filepath.Join(dirs["candidate"], "skein")
	t.Setenv("PATH", dirs["installed"]+":/usr/bin:/bin")
	runsAs(t, candidate)
	plist, _ := launchd().UnitFile("dev.skein.engine")

	// the dry run says the refusal before a person applies it
	con.SetDryRun(true)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if flat := strings.Join(strings.Fields(out), " "); code != ending.Code(ending.Usage) || !strings.Contains(flat, "--apply would refuse: this binary, "+candidate+", is not the installed skein "+installed) {
		t.Fatalf("the dry run: exit %d\n%s", code, out)
	}
	con.SetDryRun(false)

	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	flat := strings.Join(strings.Fields(out), " ")
	if code != ending.Code(ending.Refused) || !strings.Contains(flat, "not the installed skein "+installed) || !strings.Contains(flat, "--watch-binary=this") {
		t.Fatalf("a candidate's up --apply --watch: exit %d\n%s", code, out)
	}
	if exists(plist) || len(handed(t)) != 0 || strings.Contains(strings.Join(launchctlCalls(t), " "), "bootstrap") {
		t.Fatalf("the refused watch was written or loaded: %v", launchctlCalls(t))
	}
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true, WatchBinary: "mine"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("--watch-binary=mine: exit %d", code)
	}

	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true, WatchBinary: "this"}) })
	flat = strings.Join(strings.Fields(out), " ")
	if code != 0 || !strings.Contains(flat, "the watch runs this binary, "+candidate+", not the installed skein "+installed) {
		t.Fatalf("--watch-binary=this: exit %d\n%s", code, out)
	}
	plistHas(t, plist, "<string>"+engine.Beside(candidate)+"</string>")
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "runs "+engine.Beside(candidate)+", not "+engine.Beside(installed)+" beside the installed skein") {
		t.Errorf("doctor: %s", w)
	}
}

// On macOS, launchd's first spawn after kickstart -k was refused by
// code signing (last exit OS_REASON_CODESIGNING), and a plain kickstart a
// minute later ran it. up --apply --watch restarts the watch through
// go-proc/service, which reads the job after its -k and kickstarts it once
// more without -k; doctor names a watch left so as failed, its
// reason shown, and skein decides on no word of it.
//
// What it costs when this fails: the watch an upgrade restarts stays down,
// "spawn scheduled", while every sign but launchctl print says it runs.
func TestAWatchRefusedByCodeSigningIsKickstartedOnceMore(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
		t.Fatal(err)
	}
	runsAs(t, bin)
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); code != 0 {
		t.Fatalf("load: %d", code)
	}
	job := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs", "dev.skein.engine")
	b, err := os.ReadFile(job) //nolint:gosec // the fake's own job
	if err != nil {
		t.Fatal(err)
	}
	plist, _, _ := strings.Cut(string(b), "\n")
	if err := os.WriteFile(job, []byte(plist+"\n0\n"), 0o600); err != nil { // loaded, its watch not running
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_CODESIGN", "1")
	log := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "calls.log")
	had, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	all, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	calls := strings.ReplaceAll(strings.TrimSpace(string(all[len(had):])), "\n", " | ")
	if code != 0 || !strings.Contains(calls, "kickstart -k gui/") || !strings.Contains(calls, fmt.Sprintf("kickstart gui/%d/dev.skein.engine", os.Getuid())) { //nolint:forbidigo // the gui domain go-proc/service names, by this user's id
		t.Fatalf("exit %d\ncalls: %s\n%s", code, calls, out)
	}
	if b, _ := os.ReadFile(job); strings.Contains(string(b), "CODESIGNING") { //nolint:gosec // the fake's own job
		t.Errorf("the watch is still refused:\n%s", b)
	}

	if err := os.WriteFile(job, []byte(plist+"\n0\nOS_REASON_CODESIGNING\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "dev.skein.engine is failed (OS_REASON_CODESIGNING)"
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, want) {
		t.Errorf("doctor:\n%s", w)
	}
}

// launchctl print keeps an earlier refusal's last exit reason while
// the job runs again, as the Mac's did at runs = 6. A running watch with it
// is left alone: doctor reads it as running, and a restart's read after
// its kickstart -k runs no second kickstart.
//
// What it costs when this fails: every doctor on a machine that once hit
// the refusal warns for good, and every up kickstarts a running watch.
func TestARunningWatchWithAnOldRefusalIsLeftAlone(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
		t.Fatal(err)
	}
	runsAs(t, bin)
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); code != 0 {
		t.Fatalf("load: %d", code)
	}
	job := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs", "dev.skein.engine")
	b, _ := os.ReadFile(job) //nolint:gosec // the fake's own job
	plist, _, _ := strings.Cut(string(b), "\n")
	if err := os.WriteFile(job, []byte(plist+"\n41448\nOS_REASON_CODESIGNING\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "dev.skein.engine is running acme's watch") {
		t.Errorf("doctor on a running watch:\n%s", w)
	}
	log := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "calls.log")
	had, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	if err := launchd().Restart(context.Background(), "dev.skein.engine"); err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	if after := string(all[len(had):]); strings.Count(after, "kickstart") != 1 || !strings.Contains(after, "kickstart -k") {
		t.Errorf("a running watch was kickstarted again:\n%s", after)
	}
}

// setup's plan (#3559) says the view's launchd agent first, and
// --apply writes it and loads it; launchd listens on machine.toml's
// view_addr, a loopback IP, and starts the installed skein's view --all.
// Again, unchanged, nothing. A view_addr that is not loopback writes no
// plist, and setup says so and does not end as done.
//
// What it costs when this fails: launchd listens for the view beyond
// loopback, or a candidate binary serves the view at every request.
func TestSetupInstallsTheViewsLaunchdAgentOnLoopback(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	swap(t, &skeinPath, func() string { return "/opt/candidate/skein" })
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return "/opt/skein", "the test" })
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	_ = os.MkdirAll(filepath.Join(cfg, "skein"), 0o700)
	machineToml := func(addr string) {
		_ = os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte("view_addr = \""+addr+"\"\n"), 0o600)
	}
	machineToml("127.0.0.1:7499")
	plist, _ := launchd().UnitFile(viewLabel)

	dryRun(t, true)
	out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	if !strings.Contains(out, "would install") || !strings.Contains(out, "dev.skein.view.plist") || exists(plist) {
		t.Errorf("dry run:\n%s", out)
	}
	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	b, err := os.ReadFile(plist)
	if err != nil {
		t.Fatalf("no plist: %v\n%s", err, out)
	}
	pl := string(b)
	for _, w := range []string{"<string>/opt/skein</string>\n\t\t<string>view</string>\n\t\t<string>--all</string>",
		"<key>SockNodeName</key>\n\t\t\t<string>127.0.0.1</string>", "<key>SockServiceName</key>\n\t\t\t<string>7499</string>"} {
		if !strings.Contains(pl, w) {
			t.Errorf("the view's plist lacks %q:\n%s", w, pl)
		}
	}
	if strings.Contains(pl, "candidate") || strings.Contains(pl, "RunAtLoad") {
		t.Errorf("the view's plist:\n%s", pl)
	}
	if calls := strings.Join(launchctlCalls(t), " "); !strings.Contains(calls, "bootstrap") {
		t.Errorf("launchctl calls: %s", calls)
	}

	if out, _ := capture(t, func() int { return Setup(SetupOptions{File: p.file}) }); strings.Contains(out, "dev.skein.view") {
		t.Errorf("again, unchanged:\n%s", out)
	}

	machineToml("0.0.0.0:7499")
	_ = os.Remove(plist)
	out, code := capture(t, func() int { return Setup(SetupOptions{File: p.file}) })
	if exists(plist) || code == 0 || !strings.Contains(out, "is not loopback") {
		t.Errorf("view_addr 0.0.0.0: exit %d, plist written %v\n%s", code, exists(plist), out)
	}
}
