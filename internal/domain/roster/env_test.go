package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// env is a table merged by variable name: the narrowest level that sets a
// name wins it, a name only a general level sets stays, and config show's
// source for each variable is the file and line of the level that won.
//
// What it costs when this fails: a builder's Bash runs with a profile the
// project's config does not name (the one the shell inherited), or a
// variable a wider level set is lost when a narrower one sets another.
func TestEnvMergesByNameAndTheNarrowestLevelWins(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{
		"machine.toml":          "[defaults.env]\nAWS_PROFILE = \"machine\"\nTZ = \"UTC\"\n",
		"skein.toml":            smallRoster + "[defaults.env]\nAWS_PROFILE = \"project\"\nREGION = \"eu-west-1\"\n",
		"kinds/builder.toml":    "[env]\nAWS_PROFILE = \"kind\"\nNPM_CONFIG = \"x\"\n",
		"agents/builder-2.toml": "env = { AWS_PROFILE = \"agent\" }\n", "kinds/orchestrator.md": "x\n",
	})
	e := resolve(t, tr, "builder-2")
	want := map[string]string{"AWS_PROFILE": "agent", "TZ": "UTC", "REGION": "eu-west-1", "NPM_CONFIG": "x"}
	for k, v := range want {
		if e.Env[k] != v {
			t.Errorf("%s = %q, want %q", k, e.Env[k], v)
		}
	}
	for name, from := range map[string]string{
		"AWS_PROFILE": "agents/builder-2.toml:1",
		"TZ":          "machine.toml:3",
		"REGION":      "skein.toml:12",
		"NPM_CONFIG":  "kinds/builder.toml:3",
	} {
		src := e.Sources["env."+name]
		if len(src) != 1 || src[0].String() != from {
			t.Errorf("env.%s came from %v, want %s", name, src, from)
		}
	}
	if got := field(e, "env.AWS_PROFILE"); got != "agent" {
		t.Errorf("config show's field: %q", got)
	}
	// builder-3 has no file of its own: its kind's wins
	if e3 := resolve(t, tr, "builder-3"); e3.Env["AWS_PROFILE"] != "kind" {
		t.Errorf("builder-3: %v", e3.Env)
	}
	// the hash follows the env, so a change is drift and a restart
	other := mustTree(t, map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"})
	if resolve(t, other, "builder-2").Hash == e.Hash {
		t.Error("env is not in the hash")
	}
}

// A variable that changes, appears or goes is a named change in config
// diff, whichever side has more variables.
func TestEnvChangesAreNamedInTheDiff(t *testing.T) {
	t.Parallel()
	old := roster.Effective{Env: map[string]string{"A": "1", "GONE": "x"}}
	now := roster.Effective{Env: map[string]string{"A": "2", "NEW": "y"}}
	var got []string
	for _, c := range roster.Diff(old, now) {
		got = append(got, c.Field+":"+c.Old+">"+c.New)
	}
	if want := "env.A:1>2 env.NEW:>y env.GONE:x>"; strings.Join(got, " ") != want {
		t.Errorf("%q, want %q", strings.Join(got, " "), want)
	}
}

// A variable skein sets itself, a name no shell takes, and a value that is
// not a string are each refused where they are written.
func TestEnvRefusesWhatSkeinSetsAndWhatNoShellTakes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ body, want string }{
		{"[env]\nSKEIN_AGENT = \"x\"\n", "SKEIN_AGENT is skein's own"},
		{"[env]\nCLAUDE_CODE_SUBAGENT_MODEL = \"x\"\n", "subagent_model's"},
		{"[env]\n\"A-B\" = \"x\"\n", "is not a variable name"},
		{"[env]\nN = 3\n", "env holds an integer at N, a table of strings"},
		{"env = \"AWS_PROFILE=x\"\n", "env is a string here, a table of strings, like { NAME = \"value\" }, was expected"},
	} {
		_, err := tree(t, map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": c.body, "kinds/orchestrator.md": "x\n"})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "kinds/builder.toml:") {
			t.Errorf("%q: %v, want %q at a line of the kind's file", c.body, err, c.want)
		}
	}
}
