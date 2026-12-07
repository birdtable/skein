package service

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The plist runs the Engine, skein-engine with no argument, at login and
// again when it dies, logs under the state folder and carries setup's
// environment; it is well formed with
// a name XML reads specially, and is held to its golden (SKEIN_GOLDEN=write
// writes it again).
func TestThePlistRunsTheWatchAndKeepsItAlive(t *testing.T) {
	t.Parallel()
	if got := (Host{}).EngineLabel(); got != "dev.skein.engine" {
		t.Errorf("the Engine's label: %s", got)
	}
	b := Host{}.Unit(spec.ServiceUnit{Label: "dev.skein.engine", Skein: "/usr/local/bin/skein-engine", Dir: "/s/a&b/engine",
		Log: "/s/a&b/engine/engine.log", Args: []string{},
		Env: map[string]string{"PATH": "/usr/local/bin:/usr/bin", "XDG_STATE_HOME": "/s/a&b"}})
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(filepath.Join("testdata", "launchd.plist"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := xml.NewDecoder(strings.NewReader(string(b)))
	d.Strict = true
	for {
		if _, err := d.Token(); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("%v\n%s", err, b)
		}
	}
	want, err := os.ReadFile(filepath.Join("testdata", "launchd.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Errorf("the plist:\n%s\nwant testdata/launchd.plist:\n%s", b, want)
	}
}

// The PATH reaches skein, tmux and the runtime where setup found
// them, keeps setup's own folders after, and ends on launchd's default.
func TestTheLaunchdPathReachesTheTools(t *testing.T) {
	t.Parallel()
	tm, cl, bare := t.TempDir(), t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(tm, "tmux"), filepath.Join(cl, "claude")} {
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(bare, "claude"), nil, 0o600)
	path := strings.Join([]string{bare, "relative", cl, tm}, string(filepath.ListSeparator))
	got := filepath.SplitList(Host{}.UnitPath("/opt/skein/bin/skein", path, "claude"))
	want := []string{"/opt/skein/bin", tm, cl, bare, "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if strings.Join(got, ":") != strings.Join(want, ":") {
		t.Errorf("%v\nwant %v", got, want)
	}
}

// With a Socket, the plist runs skein view when launchd's
// socket is first asked: its Sockets key "view" names the loopback IP and
// port, and it has no RunAtLoad and no KeepAlive, so the view leaves when
// idle and stays gone until asked. A Socket that is not loopback writes no
// Sockets key at all.
//
// What it costs when this fails: launchd listens for the view on every
// interface, or the view runs at every login and never leaves.
func TestTheViewsPlistListensOnLoopbackOnly(t *testing.T) {
	t.Parallel()
	u := spec.ServiceUnit{Label: "dev.skein.view", Skein: "/usr/local/bin/skein", Dir: "/s",
		Log: "/s/skein/view.log", Args: []string{"view", "--all"}, Socket: "127.0.0.1:7420"}
	b := string(Host{}.Unit(u))
	for _, w := range []string{"<string>/usr/local/bin/skein</string>\n\t\t<string>view</string>\n\t\t<string>--all</string>\n\t</array>",
		"<key>Sockets</key>", "<key>view</key>", "<string>127.0.0.1</string>", "<string>7420</string>", "<string>stream</string>"} {
		if !strings.Contains(b, w) {
			t.Errorf("the view's plist lacks %q:\n%s", w, b)
		}
	}
	for _, no := range []string{"RunAtLoad", "KeepAlive", "--watch"} {
		if strings.Contains(b, no) {
			t.Errorf("the view's plist has %s:\n%s", no, b)
		}
	}
	for _, addr := range []string{"0.0.0.0:7420", "[::]:7420", "localhost:7420", "198.51.100.20:7420", "box.example.com:7420", "127.0.0.1"} {
		u.Socket = addr
		if b := string(Host{}.Unit(u)); strings.Contains(b, "Sockets") {
			t.Errorf("Socket %s wrote a Sockets key:\n%s", addr, b)
		}
	}
}
