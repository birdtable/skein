package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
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

// #138: up --apply --watch writes its project's launchd agent, with the
// watch in the foreground and this shell's PATH and HOME, loads it and
// returns; again, unchanged, it touches nothing; a plist that changed is
// booted out and loaded again; a binary newer than the running watch runs
// it again; the label loaded from a hand-made plist elsewhere is booted out
// first. down boots it out and takes the plist away, and doctor says when
// none is loaded or its watch does not run.
//
// What it costs when this fails: after a reboot no watch runs, so nothing
// wakes an agent on a message or restarts one, until a person starts it by
// hand; or two watches run for one project; or make install leaves the old
// binary watching.
func TestUpWatchLoadsItsLaunchdAgent(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	bin := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	swap(t, &skeinPath, func() string { return bin })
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
	dryRun(t, false)
	plist, _ := launchd().UnitFile("dev.skein.acme")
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

	if w := watchWarnings(context.Background(), envDirs(t), p.file); len(w) != 1 || !strings.Contains(w[0], "dev.skein.acme is not installed") {
		t.Errorf("doctor, nothing loaded: %v", w)
	}
	up("write", "load dev.skein.acme", "runs under launchd")
	st := envDirs(t).State
	home, _ := os.UserHomeDir()
	plistHas(t, plist, "<string>dev.skein.acme</string>", "<string>"+bin+"</string>", "<string>--watch</string>",
		"<string>--foreground</string>", "<key>SuccessfulExit</key>", "<key>ThrottleInterval</key>",
		"<string>--log</string>\n\t\t<string>"+filepath.Join(st, "acme", "watch.log")+"</string>",
		"<key>StandardErrorPath</key>\n\t<string>"+filepath.Join(st, "acme", "watch.crash.log")+"</string>",
		"<key>HOME</key>\n\t\t<string>"+home+"</string>", "<string>"+filepath.Dir(bin)+":"+tools+":/opt/node/bin:/usr/bin:/bin:")
	if got := strings.Join(launchctlCalls(t), " "); got != "print print print bootstrap print" {
		t.Errorf("launchctl calls: %s", got)
	}

	// Loaded, unchanged, its watch running on this binary: nothing.
	lockFile, _ := projectFile(envDirs(t), "acme", "watch.lock")
	lock, _, err := plan.LockWatch(t.Context(), lockFile, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release() //nolint:errcheck // the test's own
	if out := up("is loaded and its watch runs, unchanged"); strings.Contains(out, "load ") || strings.Contains(out, "kickstart") {
		t.Errorf("an unchanged agent was touched:\n%s", out)
	}
	if w := watchWarnings(context.Background(), envDirs(t), p.file); !onlyLoginItem(w) {
		t.Errorf("doctor, loaded and running: %v", w)
	}

	// make install: the binary is newer than the watch.
	_ = lock.Release()
	older, _, err := plan.LockWatch(t.Context(), lockFile, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer older.Release() //nolint:errcheck // the test's own
	up("kickstart dev.skein.acme the binary is newer than the watch it runs")

	// A new PATH is a new plist: booted out, loaded again.
	t.Setenv("PATH", "/opt/node2/bin:/usr/bin:/bin")
	before := len(launchctlCalls(t))
	up("unload dev.skein.acme its plist changed", "load dev.skein.acme")
	if got := strings.Join(launchctlCalls(t)[before:], " "); got != "print print bootout bootstrap print" {
		t.Errorf("a changed plist: %s", got)
	}

	// Loaded from the hand-made plist in the state folder, and not running.
	old := filepath.Join(st, "acme", "dev.skein.acme.plist")
	loadedJob(t, "dev.skein.acme", old, 0)
	if w := watchWarnings(context.Background(), envDirs(t), p.file); len(w) != 1 || !strings.Contains(w[0], "its watch does not run") {
		t.Errorf("doctor, loaded and not running: %v", w)
	}
	up("unload dev.skein.acme loaded from "+old+": one watch per project", "load dev.skein.acme")
	if j, _ := launchd().State(context.Background(), "dev.skein.acme"); j.Path != plist {
		t.Errorf("loaded from %s, not %s", j.Path, plist)
	}

	// down: a dry run boots nothing out; applied, the agent and its plist go.
	dryRun(t, true)
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), "would unload dev.skein.acme") || !exists(plist) {
		t.Fatalf("down, dry: exit %d\n%s", code, out)
	}
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || exists(plist) {
		t.Fatalf("down: exit %d\n%s", code, out)
	}
	if j, _ := launchd().State(context.Background(), "dev.skein.acme"); j.Installed {
		t.Error("down left it loaded")
	}
	if out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) }); code != 0 || !strings.Contains(out, "is not loaded") {
		t.Errorf("down again: exit %d\n%s", code, out)
	}
}

// #138: the watch launchd runs is the watch, and so is --foreground's and
// any where launchd runs none; an agent written before --foreground was on
// its line, run by the new binary, does not load itself again, which would
// boot out the process doing it.
func TestTheWatchLaunchdRunsDoesNotLoadItself(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	if watchHere(false, "acme") {
		t.Error("a person's up --apply --watch runs the watch itself")
	}
	if !watchHere(true, "acme") {
		t.Error("--foreground does not run the watch here")
	}
	t.Setenv("XPC_SERVICE_NAME", "dev.skein.other")
	if watchHere(false, "acme") {
		t.Error("another project's launchd job runs this project's watch")
	}
	t.Setenv("XPC_SERVICE_NAME", "dev.skein.acme")
	if !watchHere(false, "acme") {
		t.Error("launchd's own watch loads itself again")
	}
	t.Setenv("XPC_SERVICE_NAME", "")
	launchdHere = false
	if !watchHere(false, "acme") {
		t.Error("where launchd runs no watch, up --apply --watch runs none")
	}
}

// onlyLoginItem is whether doctor's words are the one line that a loaded
// watch starts at login.
func onlyLoginItem(w []string) bool {
	return len(w) == 1 && strings.Contains(w[0], "watch is a login item")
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
	swap(t, &skeinPath, func() string { return candidate })
	plist, _ := launchd().UnitFile("dev.skein.acme")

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
	if exists(plist) || strings.Contains(strings.Join(launchctlCalls(t), " "), "bootstrap") {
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
	plistHas(t, plist, "<string>"+candidate+"</string>")
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "runs "+candidate+", not the installed skein "+installed) {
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
	bin := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
		t.Fatal(err)
	}
	swap(t, &skeinPath, func() string { return bin })
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); code != 0 {
		t.Fatalf("load: %d", code)
	}
	job := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs", "dev.skein.acme")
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
	if code != 0 || !strings.Contains(calls, "kickstart -k gui/") || !strings.Contains(calls, fmt.Sprintf("kickstart gui/%d/dev.skein.acme", os.Getuid())) { //nolint:forbidigo // the gui domain go-proc/service names, by this user's id
		t.Fatalf("exit %d\ncalls: %s\n%s", code, calls, out)
	}
	if b, _ := os.ReadFile(job); strings.Contains(string(b), "CODESIGNING") { //nolint:gosec // the fake's own job
		t.Errorf("the watch is still refused:\n%s", b)
	}

	if err := os.WriteFile(job, []byte(plist+"\n0\nOS_REASON_CODESIGNING\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "dev.skein.acme is failed (OS_REASON_CODESIGNING)"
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
	bin := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
		t.Fatal(err)
	}
	swap(t, &skeinPath, func() string { return bin })
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); code != 0 {
		t.Fatalf("load: %d", code)
	}
	job := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "jobs", "dev.skein.acme")
	b, _ := os.ReadFile(job) //nolint:gosec // the fake's own job
	plist, _, _ := strings.Cut(string(b), "\n")
	if err := os.WriteFile(job, []byte(plist+"\n41448\nOS_REASON_CODESIGNING\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "dev.skein.acme is running") {
		t.Errorf("doctor on a running watch:\n%s", w)
	}
	log := filepath.Join(os.Getenv("SKEIN_FAKE_LAUNCHCTL_DIR"), "calls.log")
	had, _ := os.ReadFile(log) //nolint:gosec // the fake's own log
	if err := launchd().Restart(context.Background(), "dev.skein.acme"); err != nil {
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
