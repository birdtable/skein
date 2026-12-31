package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	goproc "github.com/birdtable/go-proc/proc"
	gp "github.com/birdtable/go-proc/service"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// onlyTheFake fails t before anything runs unless launchctl is the fake
// newProject placed: a test
// pointed at the machine's launchctl would load a job into the person's
// own launchd (R8). Off macOS it skips t, as onlyLaunchd does.
func onlyTheFake(t *testing.T) {
	t.Helper()
	onlyLaunchd(t)
	if got := os.Getenv("SKEIN_LAUNCHCTL"); got == "" || got != placedLaunchctl {
		t.Fatalf("the login service's tool is %q, not the fake %q: a test never runs the machine's", got, placedLaunchctl)
	}
	// the plist goes to ~/Library/LaunchAgents, the one folder
	// go-proc/service writes it to: a home of the test's own
	isolate.Home(t, t.TempDir())
}

// onlyLaunchd skips t off macOS: go-proc/service drives the system it runs
// on, and launchctl is macOS's. A test whose cases each call onlyTheFake
// calls it first, so the test skips and not each case.
func onlyLaunchd(t *testing.T) {
	t.Helper()
	if Service.Manager() != spec.ManagerLaunchd {
		t.Skipf("go-proc/service drives %s here, and launchctl is launchd's", gp.HostManager()) //nolint:forbidigo // tests.admission.5: go-proc/service drives the manager it runs under alone
	}
}

// runsAs makes bin the skein this process runs as, with the Engine's
// program beside it, as a release puts the two.
func runsAs(t *testing.T, bin string) {
	t.Helper()
	swap(t, &skeinPath, func() string { return bin })
	isolate.Script(t, engine.Beside(bin), "exit 0\n")
}

// hostPATH is the PATH the login service gives a unit that names none, which
// is the system's own: a shell with nothing of the person's on it.
func hostPATH(t *testing.T) string {
	t.Helper()
	own, ok := gp.HostManager().DefaultPATH()
	if !ok {
		t.Fatalf("%s has no PATH of its own", gp.HostManager())
	}
	return own
}

// skeinIn is where skein is in dir, by the name this system runs it by, as
// go-testkit names a program it places. Nothing is placed in dir.
func skeinIn(t *testing.T, dir string) string {
	t.Helper()
	return filepath.Join(dir, filepath.Base(fake.Program(t, isolate.TempDir(t), "skein")))
}

// aBinary is an executable stand-in for a skein binary, by its real path.
func aBinary(t *testing.T) string {
	t.Helper()
	p := filepath.Join(isolate.TempDir(t), "skein")
	isolate.Script(t, p, "")
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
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
	got, err := memoryList(envDirs(t).State).Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// loadedEngine loads the Engine's unit as this shell writes it, as engine
// enable and a login leave it, and gives its plist.
func loadedEngine(t *testing.T) string {
	t.Helper()
	_, unit, err := engineUnit(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := launchd().Install(t.Context(), unit); err != nil {
		t.Fatal(err)
	}
	plist, err := launchd().UnitFile(unit.Label)
	if err != nil {
		t.Fatal(err)
	}
	return plist
}

// ownsAcme puts acme on the Engine's list with this shell's settings, as a
// start of it does.
func ownsAcme(t *testing.T, file string) {
	t.Helper()
	fl, code := openFleet(envDirs(t), file)
	if fl == nil {
		t.Fatal(code)
	}
	if _, err := memoryList(envDirs(t).State).Hand(t.Context(), fl.asOwned()); err != nil {
		t.Fatal(err)
	}
}

// The Engine's one launchd agent runs the skein-engine beside the installed
// skein with this shell's PATH and HOME, and never the shell's TMPDIR or
// AWS_PROFILE. doctor says when the Engine does not look after the fleet,
// with the line that has it do so, and when its loaded unit does not run,
// with the line that starts it; a fleet it looks after under a unit that
// runs is one line.
//
// What it costs when this fails: after a reboot no round runs, so nothing
// wakes an agent on a message or restarts one, and doctor doesn't say so.
func TestDoctorReadsTheEnginesLaunchdAgent(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	runsAs(t, bin)
	// a tmux, a claude and a git of the test's own, found before the host's, so
	// the PATH is the same on every machine
	tools := t.TempDir()
	for _, name := range []string{"tmux", "claude", "git"} {
		isolate.Script(t, filepath.Join(tools, name), "exit 0\n")
	}
	t.Setenv("PATH", "/box/node/bin:"+tools+":"+hostPATH(t))
	t.Setenv("AWS_PROFILE", "a-profile")
	temp, err := goproc.TempEnv(isolate.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	tempVar, _, _ := strings.Cut(temp[0], "=")
	if os.Getenv(tempVar) == "" { // the test's own, as testkit.Main gives it
		t.Fatalf("the test has no %s, which this shell's unit must not carry", tempVar)
	}
	dryRun(t, false)

	if w := watchWarnings(context.Background(), envDirs(t), p.file); len(w) != 1 || !strings.Contains(w[0], "the Engine isn't looking after acme, so nothing restarts its agents. In "+filepath.Dir(p.file)+", run: skein fleet start") {
		t.Errorf("doctor, nothing started: %v", w)
	}
	plist := loadedEngine(t)
	ownsAcme(t, p.file)
	st := envDirs(t).State
	home, _ := os.UserHomeDir()
	plistHas(t, plist, "<string>dev.skein.engine</string>", "<string>"+engine.Beside(bin)+"</string></array>",
		"<key>SuccessfulExit</key>", "<key>ThrottleInterval</key>",
		"<key>StandardErrorPath</key><string>"+filepath.Join(st, "engine", "engine-panic.log")+"</string>",
		"<key>HOME</key><string>"+home+"</string>", "<key>PATH</key><string>"+filepath.Dir(bin)+":"+tools+":"+hostPATH(t)+"</string>")
	// no TMPDIR of the shell that wrote it, an agent's own among them, which
	// prune may empty: launchd's own is the Engine's
	if b, err := os.ReadFile(plist); err != nil || strings.Contains(string(b), "<key>"+tempVar+"</key>") {
		t.Errorf("the Engine's unit carries the caller's %s (%v):\n%s", tempVar, err, b)
	}
	if w := watchWarnings(context.Background(), envDirs(t), p.file); !onlyLoginItem(w) {
		t.Errorf("doctor, looked after and running: %v", w)
	}
	loadedJob(t, "dev.skein.engine", plist, 0)
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "the Engine does not run, so neither do acme's rounds") || !strings.Contains(w, "skein engine start runs it again") {
		t.Errorf("doctor, the Engine not running: %s", w)
	}
}

// setup moves an Engine unit that runs skein's engine run to the Engine's
// program beside skein, written again and loaded again; doctor names such a
// unit with setup's line until it is moved; setup's dry run says the move
// and changes nothing, and a unit that runs it already is left alone.
// Where skein-engine is not beside skein, as after go install, setup says
// so by name and leaves the unit as it is.
//
// What it costs when this fails: an upgraded machine's login unit runs
// skein engine run, which skein no longer has, and ends at every start, so
// no fleet's watch runs and nothing says why; or a unit is pointed at a
// program that is not there and dies at every login.
func TestSetupMovesTheEnginesUnitToItsProgram(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	st := envDirs(t).State
	old := spec.ServiceUnit{Label: "dev.skein.engine", Skein: bin, Dir: filepath.Join(st, "engine"), Log: filepath.Join(st, "engine", "engine.log"),
		Args: []string{"engine", "run"}, Env: map[string]string{appdirs.HomeVar: os.Getenv(appdirs.HomeVar)}}
	if err := launchd().Install(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	plist, _ := launchd().UnitFile("dev.skein.engine")
	program := engine.Beside(bin)
	if _, err := memoryList(st).Hand(t.Context(), spec.Fleet{Name: "acme", File: p.file}); err != nil {
		t.Fatal(err)
	}
	unmoved := "dev.skein.engine runs " + resolved(bin) + ", the installed skein, as engine run did, which skein no longer has"
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); !strings.Contains(w, unmoved) || !strings.Contains(w, "skein fleet init moves it to "+resolved(program)) {
		t.Errorf("doctor does not name the unit that runs engine run with setup's line:\n%s", w)
	}

	dryRun(t, true)
	out, _ := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	if flat := strings.Join(strings.Fields(out), " "); !strings.Contains(flat, "would write "+plist+" runs "+program+", the Engine's program beside skein") {
		t.Errorf("setup's dry run does not say the move:\n%s", out)
	}
	plistHas(t, plist, "<string>"+bin+"</string><string>engine</string><string>run</string>")

	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	plistHas(t, plist, "<string>"+program+"</string></array>")
	if b, _ := os.ReadFile(plist); strings.Contains(string(b), "<string>run</string>") {
		t.Errorf("setup left the Engine's unit running engine run:\n%s\n%s", b, out)
	}
	if j, _ := launchd().State(t.Context(), "dev.skein.engine"); !j.Installed {
		t.Error("setup did not load the Engine's unit again")
	}
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); strings.Contains(w, "as engine run did") {
		t.Errorf("doctor still names the moved unit:\n%s", w)
	}
	if _, err := memoryList(st).Take(t.Context(), "acme"); err != nil {
		t.Fatal(err)
	}
	calls := len(launchctlCalls(t))
	if out, _ := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) }); strings.Contains(out, "dev.skein.engine") && strings.Contains(out, "write") {
		t.Errorf("setup moved a unit that runs skein-engine already:\n%s", out)
	}
	if got := launchctlCalls(t)[calls:]; slices.Contains(got, "bootstrap") {
		t.Errorf("setup loaded an unchanged Engine unit again: %v", got)
	}

	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	moved, _ := os.ReadFile(plist)
	out, _ = capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	if !strings.Contains(flat, "skein-engine is not at "+program+", beside this skein") || !strings.Contains(flat, "go install gives skein alone") ||
		!strings.Contains(flat, "dev.skein.engine is left as it is") {
		t.Errorf("setup with no skein-engine beside skein:\n%s", out)
	}
	if b, _ := os.ReadFile(plist); string(b) != string(moved) {
		t.Errorf("setup changed the Engine's unit with no skein-engine to run:\n%s", b)
	}
}

// setup writes machine.toml's [engine] into the Engine's unit: the pause,
// and with restart off no start again, said in the plan; a machine.toml
// that goes back moves the unit back.
//
// What it costs when this fails: the owner's say never reaches the unit the
// service manager reads.
func TestSetupWritesTheMachinesRestartIntoTheUnit(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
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
		out, _ := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
		return strings.Join(strings.Fields(out), " ")
	}

	dryRun(t, false)
	setup("[engine]\nrestart_pause = \"5m\"\n")
	plistHas(t, plist, "<key>SuccessfulExit</key>", "<key>ThrottleInterval</key><integer>300</integer>")
	if out := setup("[engine]\nrestart = \"off\"\n"); !strings.Contains(out, "not again if it dies: engine.restart is off") {
		t.Errorf("setup does not say the restart is off:\n%s", out)
	}
	if b, _ := os.ReadFile(plist); strings.Contains(string(b), "KeepAlive") || !strings.Contains(string(b), "RunAtLoad") {
		t.Errorf("engine.restart off:\n%s", b)
	}
	setup("")
	plistHas(t, plist, "<key>SuccessfulExit</key>", "<key>ThrottleInterval</key><integer>60</integer>")
}

// onlyLoginItem is whether doctor's words are the one line that the
// Engine runs the fleet's watch and starts at login.
func onlyLoginItem(w []string) bool {
	return len(w) == 1 && strings.Contains(w[0], "Engine is a login item")
}

// doctor names the Engine's unit that runs another binary than the one beside
// the installed skein, and the line that moves it.
//
// What it costs when this fails: a candidate's engine runs every fleet's
// rounds, every login and after every crash, and nothing says so.
func TestDoctorNamesAUnitThatRunsACandidate(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	dirs := map[string]string{"installed": realOf(t, t.TempDir()), "candidate": realOf(t, t.TempDir())} // /var is /private/var on a Mac
	for _, d := range dirs {
		isolate.Script(t, filepath.Join(d, "skein"), "")
	}
	installed, candidate := filepath.Join(dirs["installed"], "skein"), filepath.Join(dirs["candidate"], "skein")
	t.Setenv("PATH", dirs["installed"]+":"+hostPATH(t))
	runsAs(t, candidate)
	plistHas(t, loadedEngine(t), "<string>"+engine.Beside(candidate)+"</string>")
	ownsAcme(t, p.file)
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "runs "+engine.Beside(candidate)+", not "+engine.Beside(installed)+" beside the installed skein") || !strings.Contains(w, "skein fleet init") {
		t.Errorf("doctor: %s", w)
	}
}

// On macOS, launchd's first spawn of a replaced program was refused by
// code signing (last exit OS_REASON_CODESIGNING), and a plain kickstart a
// minute later ran it. A restart of the Engine unloads the unit, loads it
// again and then kickstarts it, which runs one so refused; doctor names a watch left so as failed, its
// reason shown, and skein decides on no word of it.
//
// What it costs when this fails: the watch an upgrade restarts stays down,
// "spawn scheduled", while every sign but launchctl print says it runs.
func TestAWatchRefusedByCodeSigningIsKickstartedOnceMore(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	isolate.Script(t, bin, "")
	runsAs(t, bin)
	t.Setenv("PATH", hostPATH(t))
	loadedEngine(t)
	ownsAcme(t, p.file)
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
	err = launchd().Restart(t.Context(), "dev.skein.engine")
	all, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	calls := strings.ReplaceAll(strings.TrimSpace(string(all[len(had):])), "\n", " | ")
	if err != nil || !strings.Contains(calls, "bootout gui/") || !strings.Contains(calls, fmt.Sprintf("kickstart gui/%d/dev.skein.engine", os.Getuid())) { //nolint:forbidigo // the gui domain go-proc/service names, by this user's id
		t.Fatalf("%v\ncalls: %s", err, calls)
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
// is left alone: doctor reads it as running, and a start ends nothing.
//
// What it costs when this fails: every doctor on a machine that once hit
// the refusal warns for good, and every start ends a running watch.
func TestARunningWatchWithAnOldRefusalIsLeftAlone(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	bin := filepath.Join(isolate.TempDir(t), "skein")
	isolate.Script(t, bin, "")
	runsAs(t, bin)
	t.Setenv("PATH", hostPATH(t))
	loadedEngine(t)
	ownsAcme(t, p.file)
	job := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs", "dev.skein.engine")
	b, _ := os.ReadFile(job) //nolint:gosec // the fake's own job
	plist, _, _ := strings.Cut(string(b), "\n")
	if err := os.WriteFile(job, []byte(plist+"\n41448\nOS_REASON_CODESIGNING\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "dev.skein.engine is running acme's rounds") {
		t.Errorf("doctor on a running watch:\n%s", w)
	}
	log := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "calls.log")
	had, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	if err := launchd().Start(context.Background(), "dev.skein.engine"); err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	if after := string(all[len(had):]); strings.Contains(after, "bootout") || strings.Contains(after, "kickstart -k") {
		t.Errorf("a start ended a running watch:\n%s", after)
	}
}

// A start of a fleet the running Engine does not look after yet puts the
// fleet on its list and touches no unit, a person's from a shell whose own
// unit would differ and an agent's alike: the Engine every fleet shares is
// not unloaded, loaded or kicked, and an unloaded one is not installed.
//
// What it costs when this fails: a fleet's first start, an agent's too,
// takes the Engine down, and with it every fleet's hooks, or turns on a
// start at login nobody asked for.
func TestAFleetStartNeverTouchesTheEnginesUnit(t *testing.T) {
	onlyLaunchd(t)
	for _, c := range []struct {
		who    string
		loaded bool
	}{{"", true}, {"builder-2", true}, {"", false}} {
		t.Run(fmt.Sprintf("by %q, loaded %t", c.who, c.loaded), func(t *testing.T) {
			p := newProject(t, fmt.Sprintf(twoAgents, 2))
			swap(t, &loginServiceHere, true)
			onlyTheFake(t)
			bin := filepath.Join(isolate.TempDir(t), "skein")
			if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil {
				t.Fatal(err)
			}
			runsAs(t, bin)
			t.Setenv("PATH", hostPATH(t))
			if c.loaded {
				loadedEngine(t)
			}
			t.Setenv("PATH", isolate.TempDir(t)+":"+hostPATH(t)) // another shell, whose unit differs
			door := doneDoor()
			swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
			dryRun(t, false)
			t.Setenv("SKEIN_AGENT", c.who)
			before := len(launchctlCalls(t))
			out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
			if got := handed(t); code != 0 || len(got) != 1 || got[0].Name != "acme" {
				t.Errorf("fleet start: exit %d, the Engine's list %v\n%s", code, got, out)
			}
			for _, call := range launchctlCalls(t)[before:] {
				if call != "print" && !strings.HasPrefix(call, "print-") {
					t.Errorf("fleet start called launchctl %s:\n%s", call, out)
				}
			}
		})
	}
}
