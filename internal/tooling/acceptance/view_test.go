package acceptance

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fixtures is the view's made-up machine: Claude's folder of the acme
// fleet, the account switcher's files and machine.toml, with a registry of
// acme and tidy in a state folder of the test's own.
func fixtures(t *testing.T) map[string]string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "view", "read", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	state, config, claude := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "claude")
	// Claude's folder is copied, so no two cases run side by side on one folder
	if err := os.CopyFS(claude, os.DirFS(filepath.Join(root, "claude"))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state, "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	reg := ""
	for _, p := range []string{"acme", "tidy"} {
		reg += fmt.Sprintf("[project.%s]\nfile = %q\nregistered = 2026-10-21T08:00:00Z\n\n", p, filepath.Join(root, p, "skein.toml"))
	}
	if err := os.WriteFile(filepath.Join(state, "skein", "projects.toml"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "machine.toml"))
	_ = os.MkdirAll(filepath.Join(config, "skein"), 0o700)
	_ = os.WriteFile(filepath.Join(config, "skein", "machine.toml"), b, 0o600)
	return map[string]string{
		"CLAUDE_CONFIG_DIR": claude,
		"SKEIN_CSWAP_DIR":   filepath.Join(root, "..", "..", "..", "adapters", "account", "cswap", "testdata", "cswap"),
		"XDG_STATE_HOME":    state,
		"XDG_CONFIG_HOME":   config,
		"SKEIN_PROJECT":     "",
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func getJSON(t *testing.T, url string, v any) int {
	t.Helper()
	resp, err := http.Get(url) //nolint:noctx // the binary under test, on loopback
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Errorf("%s: not JSON: %v", url, err)
		}
	}
	return resp.StatusCode
}

// The real binary serves the contract over the fixtures on loopback, as
// engine web, Skein Web: every route answers its shape, an unread value is
// null, nothing but GET is taken, and skein view finds it and says where,
// serving nothing itself.
//
// What it costs when this fails: the page works in its tests and not as a
// person runs it, or skein view serves beside it.
func TestTheViewServesTheContractThroughTheBinary(t *testing.T) {
	t.Parallel()
	env := fixtures(t)
	addr := freeAddr(t)
	p := clitest.Start(t, t.TempDir(), env, "engine", "web", "--all", "--addr", addr)
	base := "http://" + addr
	var health map[string]any
	for i := 0; ; i++ {
		resp, err := http.Get(base + "/healthz") //nolint:noctx // the binary under test
		if err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&health)
			_ = resp.Body.Close()
			break
		}
		if i > 100 {
			t.Fatalf("the view never answered: %v\n%s", err, p.Out())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if health["name"] != "skein" || health["schema"] != float64(1) {
		t.Errorf("healthz: %v", health)
	}
	var home struct {
		Projects []struct{ Name, Status string } `json:"projects"`
		Accounts []struct {
			Name       string   `json:"name"`
			SessionPct *float64 `json:"sessionPct"`
		} `json:"accounts"`
		SwitchPct *float64 `json:"switchPct"`
	}
	if code := getJSON(t, base+"/api/v1/projects", &home); code != 200 || len(home.Projects) != 2 || len(home.Accounts) != 3 || *home.SwitchPct != 85 {
		t.Errorf("home %d: %+v", code, home)
	}
	if home.Accounts[2].SessionPct != nil {
		t.Error("an account whose usage row is another's has a share")
	}
	var snap struct {
		Agents []struct {
			Name, State    string
			Responsibility *string `json:"responsibility"`
			Usage          any     `json:"usage"`
		} `json:"agents"`
	}
	if code := getJSON(t, base+"/api/v1/p/acme/snapshot", &snap); code != 200 || len(snap.Agents) != 4 {
		t.Fatalf("snapshot %d: %+v", code, snap)
	}
	for _, a := range snap.Agents {
		// The fixtures' pids are not this machine's processes: no session
		// of theirs is live here, so none is working, and none has a tree.
		if a.State == "working" || a.Usage != nil {
			t.Errorf("%s read as live on this machine: %+v", a.Name, a)
		}
	}
	if snap.Agents[1].Responsibility != nil || snap.Agents[0].Responsibility == nil {
		t.Errorf("responsibility: %+v", snap.Agents)
	}
	for path, code := range map[string]int{
		"/api/v1/p/acme/snapshot?at=2026-10-01T12:00:00Z":                                     200,
		"/api/v1/p/acme/agents/hub?from=2026-10-21T00:00:00Z&to=2026-10-21T13:00:00Z":         200,
		"/api/v1/p/acme/history?from=2026-10-19T00:00:00Z&to=2026-10-21T13:00:00Z&bucket=day": 200,
		"/api/v1/p/acme/relations?agent=builder-2":                                            200,
		"/api/v1/capacity?profile=mini":                                                       200,
		"/api/v1/p/shop/snapshot":                                                             404,
		"/api/v1/p/acme/history?bucket=week":                                                  400,
	} {
		if got := getJSON(t, base+path, nil); got != code {
			t.Errorf("%s: %d, want %d", path, got, code)
		}
	}
	var hub struct {
		Messages []struct{ Provenance string } `json:"messages"`
	}
	getJSON(t, base+"/api/v1/p/acme/agents/hub?from=2026-10-21T00:00:00Z&to=2026-10-21T13:00:00Z", &hub)
	if len(hub.Messages) != 5 {
		t.Errorf("hub's messages: %+v", hub.Messages)
	}
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/projects", strings.NewReader("{}")) //nolint:noctx // the binary under test
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("a POST: %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}
	second := clitest.Run(t, env, "view", "--project", "acme", "--addr", addr)
	if second.Code != 0 || !strings.Contains(second.Out(), "Skein Web answers on http://"+addr+"/p/acme/") || strings.Contains(second.Out(), "serving the view") {
		t.Errorf("skein view: exit %d:\n%s", second.Code, second.Out())
	}
	if r := p.Stop(); !strings.Contains(r.Out(), "serving the view on http://"+addr+"/") {
		t.Errorf("Skein Web said:\n%s", r.Out())
	}
}

// skein view, which served the page from its own process before the
// Engine did, serves nothing through the binary: with nothing on its
// address it ends, naming the Engine's start, and the address is still
// free; Skein Web is engine web's, the Engine's own process (above).
//
// What it costs when this fails: skein view serves beside the Engine
// again, a second process with the page on the address the Engine wants.
func TestSkeinViewServesNothingItself(t *testing.T) {
	t.Parallel()
	env := fixtures(t)
	addr := freeAddr(t)
	r := clitest.Run(t, env, "view", "--all", "--addr", addr)
	if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "skein engine start") || strings.Contains(r.Out(), "serving the view") {
		t.Errorf("skein view with nothing on %s: exit %d:\n%s", addr, r.Code, r.Out())
	}
	l, err := net.Listen("tcp", addr) //nolint:noctx // a test's own check that the address is free
	if err != nil {
		t.Fatalf("skein view left %s held: %v", addr, err)
	}
	_ = l.Close()
}

// The scope rule through the binary: an unknown --project is bad usage,
// and something else on the port is refused, naming machine.toml's
// view_addr.
func TestTheViewRefusesWhatItCannotServe(t *testing.T) {
	t.Parallel()
	env := fixtures(t)
	if r := clitest.Run(t, env, "view", "--project", "shop"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "not a registered project") {
		t.Errorf("an unknown project: exit %d:\n%s", r.Code, r.Out())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) })) //nolint:gosec // a test's own stand-in
	}()
	if r := clitest.Run(t, env, "view", "--all", "--addr", l.Addr().String()); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "view_addr") {
		t.Errorf("a port held by something else: exit %d:\n%s", r.Code, r.Out())
	}
}

// status names the context each agent compacts at from its kind's file,
// as the start passes it as --autocompact: an agent's one line in the
// roster sets no context.
//
// What it costs when this fails: every agent of a one-line roster read
// "context unread" with no limit, in the second live trial.
func TestStatusNamesTheKindsContext(t *testing.T) {
	t.Parallel()
	root, _, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	_ = os.MkdirAll(filepath.Join(root, "kinds"), 0o700)
	p := filepath.Join(root, "kinds", "builder.toml")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(b, []byte("\ncontext = 120_000\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("check"); r.Code != 0 {
		t.Fatalf("check: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("status"); !strings.Contains(r.Out(), "context unread of 120") {
		t.Errorf("status: exit %d:\n%s", r.Code, r.Out())
	}
}
