package main

import (
	"context"
	"encoding/json"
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

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/engine/host/hookport"
	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/hook"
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
// port named it answers each entry of the plugin that asks there, with a
// session's token, and has the port on record, until the Engine ends; and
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
	served := func(want int, when string) {
		t.Helper()
		if got, err := hooktoken.Served(d.State); err != nil || got.Port != want || (want != 0) != (got.PID == os.Getpid()) {
			t.Errorf("%s, the port on record is %+v, %v; want %d by this process", when, got, err, want)
		}
	}
	if err := os.MkdirAll(filepath.Join(d.State, spec.EngineSocketFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := hooktoken.Serving(d.State, 48417); err != nil { // as an Engine that was killed leaves it
		t.Fatal(err)
	}
	hookPort(d, say)(t.Context(), allows{}) // off: it returns at once
	served(0, "with no machine file")
	for _, body := range []string{"[engine]\n", "[engine]\nhttp_hook = 80\n"} {
		write(body)
		hookPort(d, say)(t.Context(), allows{})
		served(0, body)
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
	served(at.Port, "on")
	key, err := hooktoken.ReadKey(d.State)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hooktoken.Mint(key, spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	// the entries a session's own plugin asks with, each sent as the runtime sends it
	files, err := claude.Plugin{}.PluginFiles(httphook.Plugin(hook.Plugin(filepath.Join(root, "skein")), at.Port))
	if err != nil {
		t.Fatal(err)
	}
	var plugin struct {
		Hooks map[string][]struct {
			Hooks []struct {
				URL     string
				Headers map[string]string
			}
		}
	}
	if err := json.Unmarshal(files["hooks/hooks.json"], &plugin); err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, g := range plugin.Hooks["PreToolUse"] {
		for _, e := range g.Hooks {
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.URL, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range e.Headers {
				r.Header.Set(k, strings.ReplaceAll(v, "$"+spec.EnvHookToken, token))
			}
			resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := resp.Body.Close(); err != nil || resp.StatusCode != http.StatusOK {
				t.Errorf("%s answered %d, %v", e.URL, resp.StatusCode, err)
			}
			asked++
		}
	}
	if asked != 3 {
		t.Errorf("the plugin asks %d entries over http, want 3: the plain one, the gate's and the ask guard's", asked)
	}
	stop()
	<-ended
	served(0, "once it ended")
}
