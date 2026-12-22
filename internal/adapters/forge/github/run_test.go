package github

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// steppedGh is a gh that does steps, placed for this test: SKEIN_GH names it.
func steppedGh(t *testing.T, steps ...fake.Step) {
	t.Helper()
	t.Setenv("SKEIN_GH", fake.Program(t, t.TempDir(), "gh", steps...))
}

// fakeScript is a gh that runs body through sh, for the one test whose gh
// holds a FIFO open in a child, which no step does: SKEIN_GH names it.
func fakeScript(t *testing.T, body string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", p)
}

// A gh that starts a child and hangs is ended with the child
// at the deadline, and the error names the time it was given.
//
// What it costs when this fails: a hung gh, or the gh it started, outlives
// skein's read and holds the round that waits on it.
//
// The child holds the write end of a FIFO the test reads: the read ends
// when the last writer is gone, which is the child's end, so the test waits
// on that and never on a clock it polls.
func TestAHungGhIsEndedWithItsChildAtTheDeadline(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_GH and swaps ghTimeout
	dir := t.TempDir()
	fifo, pidFile := filepath.Join(dir, "held"), filepath.Join(dir, "child")
	filestest.Pipe(t, fifo, 0o600)
	fakeScript(t, "sleep 60 3>"+fifo+" & echo $! > "+pidFile+"\nwait")
	gone := make(chan error, 1)
	go func() {
		f, err := os.Open(fifo)
		if err == nil {
			_, err = io.Copy(io.Discard, f)
			_ = f.Close()
		}
		gone <- err
	}()

	old := ghTimeout
	ghTimeout = 500 * time.Millisecond
	t.Cleanup(func() { ghTimeout = old })

	_, err := run(context.Background(), "acme/shop#62", "api", "repos/acme/shop/issues/62")
	if err == nil || !strings.Contains(err.Error(), "no answer in 500ms") {
		t.Fatalf("a hung gh: %v", err)
	}
	select {
	case err := <-gone:
		if err != nil {
			t.Fatalf("the child's FIFO: %v", err)
		}
	case <-time.After(5 * time.Second):
		b, _ := os.ReadFile(pidFile)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			if _, err := standin.Note(pid).End(0); errors.Is(err, standin.ErrStartUnread) {
				t.Error(err)
			}
		}
		t.Fatalf("gh's child %s outlived the read", strings.TrimSpace(string(b)))
	}
}

// A gh that writes past 1 MiB is cut off, and the error says so.
//
// What it costs when this fails: a gh that runs away fills skein's memory
// with an answer it cannot use.
func TestAGhPastTheCapIsCutOff(t *testing.T) { //nolint:paralleltest // serial: fakeScript sets SKEIN_GH
	steppedGh(t, fake.OutBytes(make([]byte, 2<<20)))
	_, err := run(context.Background(), "acme/shop#62", "api", "repos/acme/shop/issues/62")
	if err == nil || !strings.Contains(err.Error(), "it wrote past 1048576 bytes") {
		t.Fatalf("a gh past the cap: %v", err)
	}
}

// gh sees only proc.Bare's names and the five it needs, and a
// fake SKEIN_GH names its answer file besides; nothing else of skein's
// environment reaches it.
//
// What it costs when this fails: every variable of the agent's session,
// tokens of other tools among them, is handed to gh.
func TestGhSeesOnlyTheKeptVariables(t *testing.T) {
	steppedGh(t, fake.PrintEnv())
	t.Setenv("GH_TOKEN", "t")
	t.Setenv("SKEIN_FAKE_GH_STATE", "/nowhere")
	t.Setenv("ACME_SECRET", "not for gh")
	b, err := run(context.Background(), "acme/shop#62", "api", "repos/acme/shop/issues/62")
	if err != nil {
		t.Fatal(err)
	}
	allowed := append([]string{"SKEIN_FAKE_GH_STATE"}, ghEnv()...)
	for _, kv := range proc.Bare() { // PATH, LANG and the home names, as this system calls them
		name, _, _ := strings.Cut(kv, "=")
		allowed = append(allowed, name)
	}
	var names []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		name, _, _ := strings.Cut(line, "=")
		names = append(names, name)
		if !slices.Contains(allowed, name) {
			t.Errorf("gh saw %s", line)
		}
	}
	if !slices.Contains(names, "GH_TOKEN") || !slices.Contains(names, "SKEIN_FAKE_GH_STATE") {
		t.Errorf("gh did not see its token or its fake's state: %v", names)
	}
}

// gh behind a proxy, or trusting a certificate of the
// network's own, still reaches its host: the proxy and certificate variables
// pass to it beside its token.
//
// What it costs when this fails: on such a network every read of a ticket
// fails, and the phase and the forge read as unread.
func TestGhKeepsItsProxyAndCertificates(t *testing.T) { //nolint:paralleltest // serial: it sets the proxy and certificate variables
	steppedGh(t, fake.PrintEnv())
	want := map[string]string{"HTTPS_PROXY": "http://proxy.example.com:3128", "NO_PROXY": "example.com", "SSL_CERT_FILE": "/etc/acme/ca.pem"}
	for k, v := range want {
		t.Setenv(k, v)
	}
	b, err := run(context.Background(), "acme/shop#62", "api", "repos/acme/shop/issues/62")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range want {
		if !strings.Contains("\n"+string(b), "\n"+k+"="+v+"\n") {
			t.Errorf("gh did not see %s=%s:\n%s", k, v, b)
		}
	}
}

// On Windows gh keeps its login under %APPDATA%\GitHub CLI, so APPDATA is
// one of the names gh is given, and it reaches gh. Drop it from ghEnv and
// the Contains guard goes red.
//
// What it costs when this fails: on a Windows PC the Engine's worker's gh is
// logged out, so every publish it is asked for fails and the agent's work
// never reaches the forge.
func TestGhKeepsItsWindowsLogin(t *testing.T) {
	if !slices.Contains(ghEnv(), "APPDATA") {
		t.Fatal("ghEnv does not keep APPDATA, where gh's login lives on Windows")
	}
	steppedGh(t, fake.PrintEnv())
	appData := `C:\Users\someone\AppData\Roaming`
	t.Setenv("APPDATA", appData)
	b, err := run(context.Background(), "acme/shop#62", "api", "repos/acme/shop/issues/62")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains("\n"+string(b), "\nAPPDATA="+appData+"\n") {
		t.Errorf("gh did not see APPDATA=%s:\n%s", appData, b)
	}
}
