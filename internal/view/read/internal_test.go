package read

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/proc"
	api "github.com/birdtable/skein/internal/app/query/shape"
)

// Every secret shape is replaced by its rule id before a message is
// served, and the words around it stay: the view shows no secret, and keeps the
// sentence it sat in. The
// planted values are built here from parts, so the repository's own
// secrets scan does not take them for real ones.
//
// What it costs when this fails: a token pasted into a message is served
// to every phone on the tailnet.
func TestASecretInAMessageIsRedactedByItsRule(t *testing.T) {
	x := strings.Repeat
	cases := map[string]string{
		"github-pat":        "push with " + "gh" + "p_" + x("A1b2", 9) + " please",
		"anthropic-api-key": "key " + "sk-" + "ant-api03-" + x("Zq9_", 8),
		"aws-access-token":  "AK" + "IA" + "Q3EGRAPHICALX7ZZ" + " in the env",
		"slack-bot-token":   "xo" + "xb-" + "1234567890-1234567890-abcdefghij",
		"jwt":               "ey" + "J" + x("a", 20) + ".ey" + "J" + x("b", 20) + "." + x("c", 12),
		"private-key":       "-----BEGIN " + "RSA PRIVATE KEY-----\nMIIE\n-----END RSA " + "PRIVATE KEY-----",
		"generic-api-key":   "the pass" + "word: " + "hunter2hunter2hunter2",
	}
	for rule, text := range cases {
		got := redact(text)
		if !strings.Contains(got, "[redacted: "+rule+"]") {
			t.Errorf("%s: %q", rule, got)
		}
	}
	if got := redact("ship #41 when green"); got != "ship #41 when green" {
		t.Errorf("a plain message changed: %q", got)
	}
	if got := redact("the pass" + "word: hunter2hunter2hunter2"); !strings.HasPrefix(got, "the password: ") {
		t.Errorf("the key's name was lost: %q", got)
	}
}

// Claude's folder for a working folder is its path with everything but a
// letter or a digit made a dash.
func TestAWorkingFoldersTranscriptsAreWhereClaudePutsThem(t *testing.T) {
	for cwd, want := range map[string]string{
		"/acme-home/agents/hub":         "/c/projects/-acme-home-agents-hub",
		"/Users/someone/src/acme.fleet": "/c/projects/-Users-someone-src-acme-fleet",
		"/srv/a_b c":                    "/c/projects/-srv-a-b-c",
	} {
		if got := filepath.ToSlash(ProjectDir("/c", cwd)); got != want {
			t.Errorf("%s: %s, want %s", cwd, got, want)
		}
	}
}

// A process in an agent's tree is a kind by its name and where it sits:
// the runtime at the root; an MCP server by "mcp" in its name, or a node,
// python or other server launcher the root started itself; a shell; or
// other, a node or a build tool further down among them. The agent's
// process list names each by its kind, and a background shell or monitor
// runs only while a live shell of the tree stands behind it.
//
// What it costs when this fails: the panel names an MCP server as the
// agent's own work, or a background shell reads as stopped while its
// shell still runs.
func TestAProcessIsKnownByItsNameAndPlace(t *testing.T) {
	for _, c := range []struct {
		p    proc.Proc
		root bool
		want string
	}{
		{proc.Proc{Name: "claude"}, true, "runtime"},
		{proc.Proc{Name: "github-mcp-server", PPID: 9}, false, "mcp"},
		{proc.Proc{Name: "node", PPID: 1}, false, "mcp"},
		{proc.Proc{Name: "node", PPID: 7}, false, "other"},
		{proc.Proc{Name: "python3.13", PPID: 1}, false, "mcp"},
		{proc.Proc{Name: "zsh", PPID: 1}, false, "shell"},
		{proc.Proc{Name: "go", PPID: 1}, false, "other"},
	} {
		if got := kindOf(c.p, c.root, 1); got != c.want {
			t.Errorf("%+v: %s, want %s", c.p, got, c.want)
		}
	}
}

// The plan says which limit binds: memory for a fleet of light CPU, CPU
// for one that runs hot.
func TestThePlanSaysWhichLimitBinds(t *testing.T) {
	mean, p95, peak := stats([]float64{1, 2, 3, 4, 100})
	if mean != 22 || p95 != 100 || peak != 100 {
		t.Errorf("%v %v %v", mean, p95, peak)
	}
	role := func(mem int64, cpu float64, n int) *api.RoleCost {
		return &api.RoleCost{Role: "builder", Agents: n, Usage: api.Usage{MemP95: &mem, CPUMean: &cpu}}
	}
	out := api.Capacity{Usable: 10 << 30, Profile: api.Profile{Cores: 10}}
	fit(&out, map[string]*api.RoleCost{"builder": role(1<<30, 1, 2)}, []string{"builder"})
	if out.Binds != "memory" || *out.Cap != 10 || out.Fits[0].Count != 10 {
		t.Errorf("memory: %+v", out)
	}
	out = api.Capacity{Usable: 10 << 30, Profile: api.Profile{Cores: 10}}
	fit(&out, map[string]*api.RoleCost{"builder": role(100<<20, 100, 1)}, []string{"builder"})
	if out.Binds != "cpu" || *out.Cap != 7 {
		t.Errorf("cpu: %+v", out)
	}
}
