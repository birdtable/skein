package claude

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A start's command carries the names of the flags it passed, in order and
// each once, for the started file, and never a value: no session id, path,
// model, name, prompt or note, and nothing the environment holds (R6,
// G-052). A value that looks like a flag is still a value.
//
// What it costs when this fails: a value from the environment, or a path
// with a person's name in it, is written to skein's state; or a change in
// what Claude does with --autocompact can't be traced to the starts that
// passed it.
func TestFlagsRecorded(t *testing.T) {
	t.Parallel()
	on := true
	s := spec.StartSpec{
		Project: "acme", Agent: "builder-2", StartID: "0d6f1c2a-3b4e-4f50-8a91-b2c3d4e5f607",
		SessionID: "8f14e45f-ceea-467a-9a36-dedd4bea2543", Dir: "/work/acme-builder-2",
		Name: "acme-builder-2", Prompt: "ticket 41 is yours", Wake: "a note from hub",
		Model: "opus", Effort: "high", Context: 400_000, RemoteControl: true, Chrome: &on,
		Mode: "bypassPermissions", AddDirs: []string{"/work/shared", "-dashed"},
		PluginDir: "/state/plugin", Plugins: []string{"/state/plugins/extra"},
		MCPConfig: "/state/mcp.json", Settings: "/state/settings.json",
		Tmp: t.TempDir(), Kind: "builder", Config: "0123456789ab",
		Home: "work", Account: "account-label-secret", AccountBy: "roster", ConfigDir: "/state/homes/claude-work",
	}
	start, err := (&Claude{}).Start(s)
	if err != nil {
		t.Fatal(err)
	}
	resume, err := (&Claude{}).Resume(spec.SessionRef{ID: s.SessionID, Transcript: "/state/homes/claude/projects/x/" + s.SessionID + ".jsonl"}, s)
	if err != nil {
		t.Fatal(err)
	}
	tail := []string{"--name", "--model", "--effort", "--autocompact", "--remote-control", "--chrome", "--permission-mode", "--add-dir", "--plugin-dir", "--mcp-config", "--strict-mcp-config", "--settings"}
	for _, c := range []struct {
		what  string
		flags []string
		argv  []string
		env   map[string]string
		want  []string
	}{
		{"start", start.Flags, start.Argv, start.Env, append([]string{"--session-id"}, tail...)},
		{"resume", resume.Flags, resume.Argv, resume.Env, append([]string{"--resume"}, tail...)},
	} {
		if !slices.Equal(c.flags, c.want) {
			t.Errorf("%s: flags %q, want %q", c.what, c.flags, c.want)
		}
		line := strings.Join(c.flags, " ")
		for _, a := range c.argv[1:] {
			if v, ok := strings.CutPrefix(a, "--remote-control="); ok {
				a = v
			}
			if !strings.HasPrefix(a, "--") || a == "-dashed" {
				if strings.Contains(line, a) {
					t.Errorf("%s: flags %q hold the value %q", c.what, line, a)
				}
			}
		}
		for k, v := range c.env {
			if v != "" && strings.Contains(line, v) {
				t.Errorf("%s: flags %q hold %s's value %q", c.what, line, k, v)
			}
		}
	}
}

// FlagNames reads a command line the way claude does: the word after a
// flag that takes one is its value, = ends a name, and -- ends the flags.
func TestFlagNamesReadsOnlyTheNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		argv []string
		want []string
	}{
		{[]string{"claude"}, nil},
		{[]string{"claude", "--model", "--effort"}, []string{"--model"}},
		{[]string{"claude", "--name=x=y", "--chrome", "--chrome"}, []string{"--name", "--chrome"}},
		{[]string{"claude", "--add-dir", "-x", "--add-dir", "/y"}, []string{"--add-dir"}},
		{[]string{"claude", "--resume", "id", "--", "--model", "opus"}, []string{"--resume"}},
		{[]string{"claude", "--autocompact", "-1", "--Upper", "--remote-control=acme"}, []string{"--autocompact", "--remote-control"}},
	} {
		if got := FlagNames(c.argv); !slices.Equal(got, c.want) {
			t.Errorf("FlagNames(%q) = %q, want %q", c.argv, got, c.want)
		}
	}
}
