package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/engine/host/door"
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

// loopback is a listener on a free loopback port, and the port. The test holds
// it until the Engine's port takes it over: a port given back and bound again
// can be another program's by then.
func loopback(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := hookport.Listen(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	at, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("it listens on %s", l.Addr())
	}
	return l, at.Port
}

// handed gives hookPort the listener the test holds, for the port it is on.
func handed(l net.Listener) func(context.Context, int) (net.Listener, error) {
	return func(_ context.Context, port int) (net.Listener, error) {
		if at := l.Addr().String(); at != hookport.Addr(port) {
			return nil, fmt.Errorf("asked to listen on port %d, the test holds %s", port, at)
		}
		return l, nil
	}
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
	hookPort(d, say, hookport.Listen)(t.Context())(t.Context(), allows{}) // off: it returns at once
	served(0, "with no machine file")
	for _, body := range []string{"[engine]\n", "[engine]\nhttp_hook = 80\n"} {
		write(body)
		hookPort(d, say, hookport.Listen)(t.Context())(t.Context(), allows{})
		served(0, body)
	}
	if _, err := hooktoken.ReadKey(d.State); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("off, it made a key: %v", err)
	}

	taken, port := loopback(t)
	write(fmt.Sprintf("[engine]\nhttp_hook = %d\n", port))
	hookPort(d, say, hookport.Listen)(t.Context())(t.Context(), allows{}) // the port is held: it returns, having said so
	if got := <-said; !strings.Contains(got, "the http hook is off") {
		t.Errorf("a held port was said as %q", got)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	serve := hookPort(d, say, handed(taken))(ctx)
	go func() { defer close(ended); serve(ctx, allows{}) }()
	if got := <-said; !strings.Contains(got, "the http hook is on, at "+hookport.Addr(port)) {
		t.Fatalf("it said %q", got)
	}
	served(port, "on")
	key, err := hooktoken.ReadKey(d.State)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hooktoken.Mint(key, spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	// the entries a session's own plugin asks with, each sent as the runtime sends it
	files, err := claude.Plugin{}.PluginFiles(httphook.Plugin(hook.Plugin(filepath.Join(root, "skein")), port))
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

// refuses is a Decider that refuses every call by exit, as a guard does.
type refuses struct{}

func (refuses) Decide(context.Context, spec.HookAsk) (spec.HookAnswer, error) {
	return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookRefuse, Exit: 2, Stderr: []byte("the phase holds it\n")}, nil
}

// A guard's refusal reaches Claude Code as the deny it reads from a 2xx.
//
// What it costs when this fails: the session is told a hook broke, not why
// its call is refused.
func TestARefusalOverHTTPIsTheRuntimesDeny(t *testing.T) {
	t.Parallel()
	got := askPort(t, refuses{}, "/gate")
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"the phase holds it"}}`
	if got.code != http.StatusOK || strings.TrimSpace(got.body) != want {
		t.Errorf("a refusal answered %d %s, want 200 %s", got.code, got.body, want)
	}
}

// portAnswer is one answer of the port.
type portAnswer struct {
	code int
	body string
}

// askPort serves the port for d as the Engine does and asks its PreToolUse
// entry, entry after the path, as a session does.
func askPort(t *testing.T, d door.Decider, entry string) portAnswer {
	t.Helper()
	root := isolate.TempDir(t)
	dirs := paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}
	if err := os.MkdirAll(filepath.Join(dirs.State, spec.EngineSocketFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	l, port := loopback(t)
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), fmt.Appendf(nil, "[engine]\nhttp_hook = %d\n", port), 0o600); err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 8)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		hookPort(dirs, func(format string, args ...any) { said <- fmt.Sprintf(format, args...) }, handed(l))(ctx)(ctx, d)
	}()
	defer func() { stop(); <-ended }()
	if got := <-said; !strings.Contains(got, "the http hook is on") {
		t.Fatalf("it said %q", got)
	}
	key, err := hooktoken.ReadKey(dirs.State)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hooktoken.Mint(key, spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+hookport.Addr(port)+hookport.Path+"/PreToolUse"+entry,
		strings.NewReader(`{"tool_name":"Read","tool_input":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	return portAnswer{resp.StatusCode, string(body)}
}

// slowFirst holds its first question until that question is given up, as a
// busy Engine does, and answers every later one.
type slowFirst struct{ asks atomic.Int32 }

func (s *slowFirst) Decide(ctx context.Context, _ spec.HookAsk) (spec.HookAnswer, error) {
	if s.asks.Add(1) == 1 {
		<-ctx.Done()
		return spec.HookAnswer{}, ctx.Err()
	}
	return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
}

// A slow Engine is not a down one over http either: the plain entry's call
// is answered alone, not refused (R9).
//
// What it costs when this fails: a busy Engine blocks every tool call of
// every session that asks over http.
func TestASlowEngineDoesNotRefuseAPlainCallOverHTTP(t *testing.T) {
	t.Parallel()
	d := &slowFirst{}
	if got := askPort(t, d, ""); got.code != http.StatusOK || got.body != "{}" {
		t.Errorf("a plain call of a slow Engine answered %d %s, want 200 {}", got.code, got.body)
	}
	if n := d.asks.Load(); n != 2 {
		t.Errorf("%d questions, want the one given up and the one answered alone", n)
	}
}

// A session that asks while the Engine is still opening waits for its
// answer, as the hook program waits for an Engine that is restarting: the
// port listens before the Engine has anyone to answer with.
//
// What it costs when this fails: every tool call made during a restart is
// refused as a broken hook.
func TestACallMadeWhileTheEngineOpensIsAnswered(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}
	if err := os.MkdirAll(filepath.Join(d.State, spec.EngineSocketFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	l, port := loopback(t)
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), fmt.Appendf(nil, "[engine]\nhttp_hook = %d\n", port), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	serve := hookPort(d, t.Logf, handed(l))(ctx)
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", hookport.Addr(port))
	if err != nil {
		t.Fatalf("before the Engine serves, a session's call is not taken: %v", err)
	}
	defer conn.Close()
	key, err := hooktoken.ReadKey(d.State)
	if err != nil {
		t.Fatal(err)
	}
	token, err := hooktoken.Mint(key, spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "POST %s/PreToolUse HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Length: 2\r\n\r\n{}",
		hookport.Path, hookport.Addr(port), token); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { defer close(ended); serve(ctx, allows{}) }()
	defer func() { stop(); <-ended }()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("it answered %d, %v", resp.StatusCode, err)
	}
}
