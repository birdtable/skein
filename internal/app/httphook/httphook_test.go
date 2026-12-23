package httphook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// writer is a runtime's plugin of one file, the address it asks at.
type writer struct{ no error }

func (writer) PluginFiles(s spec.PluginSpec) (map[string][]byte, error) {
	return map[string][]byte{"hooks.json": []byte("asks at " + s.HTTP.URL)}, nil
}
func (writer) WritePlugin(string, spec.PluginSpec) error { return nil }
func (writer) HooksFile(dir string) string               { return filepath.Join(dir, "hooks.json") }
func (writer) BinaryIn([]byte) (string, error)           { return "", nil }
func (w writer) AsksOverHTTP(string, string, string, string) error {
	return w.no
}

// ready is a start on a machine where the option is on and everything it
// needs is there.
func ready(t *testing.T) Start {
	t.Helper()
	root := isolate.TempDir(t)
	s := Start{Port: 48417, State: filepath.Join(root, "state"), Plugin: filepath.Join(root, "claude"), Writer: writer{}, Engine: up,
		Caller: spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J"}, Version: func() (string, error) { return "2.1.355", nil }}
	if _, err := hooktoken.Key(s.State); err != nil {
		t.Fatal(err)
	}
	if err := hooktoken.Serving(s.State, s.Port); err != nil {
		t.Fatal(err)
	}
	plugin(t, s, 48417)
	return s
}

// up is an Engine that answers and is this process, which Serving records.
func up() (int, error) { return os.Getpid(), nil }

// other is an Engine that answers and is another process.
func other() (int, error) { return os.Getpid() + 1, nil }

// down is no Engine.
func down() (int, error) { return 0, spec.ErrEngineDown }

// plugin writes s's http plugin for port.
func plugin(t *testing.T, s Start, port int) {
	t.Helper()
	if err := os.MkdirAll(Folder(s.Plugin), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Folder(s.Plugin), "hooks.json"), []byte("asks at "+spec.HookPortURL(port)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With everything in place a session is given the plugin that asks over
// http and a token that names it; and where any one thing is missing it is
// given neither, with why, so it asks by the hook program.
//
// What it costs when this fails: a session is pointed at a port nothing
// answers, and each of its tool calls is refused until it is started again;
// or its token is handed to a program that took a killed Engine's port.
func TestASessionAsksOverHTTPOnlyWithEverythingInPlace(t *testing.T) {
	t.Parallel()
	s := ready(t)
	folder, env, err := Session(s)
	if err != nil || folder != Folder(s.Plugin) || len(env) != 1 {
		t.Fatalf("in place: %q, %d variables, %v", folder, len(env), err)
	}
	key, err := hooktoken.ReadKey(s.State)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := hooktoken.Caller(key, env[spec.EnvHookToken]); err != nil || c != s.Caller {
		t.Errorf("its token names %+v, %v", c, err)
	}
	for name, x := range map[string]struct {
		change func(*Start)
		says   string
	}{
		"off":                      {func(s *Start) { s.Port = 0 }, ErrOff.Error()},
		"another machine":          {func(s *Start) { s.Remote = true }, "another machine"},
		"the Engine not started":   {func(s *Start) { serving(t, s.State, 0) }, "doesn't answer at port 48417"},
		"the Engine at the old":    {func(s *Start) { serving(t, s.State, 48418) }, "doesn't answer at port 48417"},
		"a killed Engine's port":   {func(s *Start) { s.Engine = down }, "not shown to be up"},
		"a former Engine's port":   {func(s *Start) { s.Engine = other }, "doesn't answer at port 48417"},
		"a version not read":       {func(s *Start) { s.Version = func() (string, error) { return "", errors.New("no claude") } }, "no claude"},
		"a sandbox":                {func(s *Start) { s.Writer = writer{errors.New("the sandbox is on")} }, "sandbox"},
		"a plugin of another port": {func(s *Start) { plugin(t, *s, 48418) }, "skein fleet init --apply"},
		"no plugin":                {func(s *Start) { s.Plugin += "x" }, "skein fleet init --apply"},
		"no key":                   {func(s *Start) { s.State = without(t, s.Port) }, "hook's key"},
		"no start":                 {func(s *Start) { s.Caller.StartID = "" }, "token"},
	} {
		s := ready(t)
		x.change(&s)
		folder, env, err := Session(s)
		if err == nil || folder != "" || env != nil || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: %q, %d variables, %v; want neither, saying %q", name, folder, len(env), err, x.says)
		}
	}
}

func serving(t *testing.T, state string, port int) {
	t.Helper()
	if err := hooktoken.Serving(state, port); err != nil {
		t.Fatal(err)
	}
}

// without is a state folder whose Engine says it serves port and whose key
// is gone.
func without(t *testing.T, port int) string {
	t.Helper()
	state := filepath.Join(isolate.TempDir(t), "state")
	if err := os.MkdirAll(filepath.Join(state, spec.EngineSocketFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	serving(t, state, port)
	return state
}

// The words say which way the option stands.
//
// What it costs when this fails: a person who set the port sees "on" while
// every session still asks the old way, or "off" while the port is open.
func TestTheWordsSayHowTheOptionStands(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		port, served int
		engine       Engine
		want         string
	}{
		"off": {0, 0, up, "off (the default)"}, "on": {48417, 48417, up, "on, at 127.0.0.1:48417"},
		"set, not served": {48417, 0, down, "does not answer yet"}, "moved": {48417, 48418, up, "does not answer yet"},
		"unset, still served":      {0, 48417, up, "off for new sessions; the Engine answers at 127.0.0.1:48417"},
		"set, its Engine killed":   {48417, 48417, down, "set to port 48417, and new sessions ask by the hook program"},
		"unset, its Engine killed": {0, 48417, down, "off for new sessions: the Engine that answered"},
		"a former Engine's":        {48417, 48417, other, "does not answer yet"},
	} {
		s := ready(t)
		serving(t, s.State, x.served)
		if got := Words(s.State, x.port, x.engine); !strings.HasPrefix(got, x.want) && !strings.Contains(got, x.want) {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}
