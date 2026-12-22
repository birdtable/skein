package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hookport"
	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// allows is a Decider that lets every call through.
type allows struct{}

func (allows) Decide(context.Context, spec.HookAsk) (spec.HookAnswer, error) {
	return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
}

// The http hook is off, no key made and nothing to serve, without a machine
// file, with one that names no port and with one that can't be read; with a
// port named it answers a session's token there until the Engine ends; and
// a port another program holds is said and ends nothing but itself.
//
// What it costs when this fails: a port is open on a machine whose person
// never asked for one, or an Engine does not start because another program
// took the port first.
func TestTheHTTPHookIsServedOnlyWhereAPortIsNamed(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}
	said := make(chan string, 8)
	say := func(format string, args ...any) { said <- fmt.Sprintf(format, args...) }
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if hookPort(d, say) != nil {
		t.Error("it is on without a machine file")
	}
	for _, body := range []string{"[engine]\n", "[engine]\nhttp_hook = 80\n"} {
		write(body)
		if hookPort(d, say) != nil {
			t.Errorf("%q turned it on", body)
		}
	}
	if _, err := hooktoken.ReadKey(d.State); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("off, it made a key: %v", err)
	}

	taken, err := hookport.Listen(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	at, ok := taken.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("it listens on %s", taken.Addr())
	}
	write(fmt.Sprintf("[engine]\nhttp_hook = %d\n", at.Port))
	serve := hookPort(d, say)
	if serve == nil {
		t.Fatal("a port named did not turn it on")
	}
	serve(t.Context(), allows{}) // the port is held: it returns, having said so
	if got := <-said; !strings.Contains(got, "the http hook is off") {
		t.Errorf("a held port was said as %q", got)
	}
	if err := taken.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); serve(ctx, allows{}) }()
	if got := <-said; !strings.Contains(got, "the http hook is on, at "+hookport.Addr(at.Port)) {
		t.Fatalf("it said %q", got)
	}
	key, err := hooktoken.ReadKey(d.State)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hooktoken.Mint(key, spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+hookport.Addr(at.Port)+hookport.Path+"/PreToolUse", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("the port answered %d, %v", resp.StatusCode, err)
	}
	stop()
	<-ended
}
