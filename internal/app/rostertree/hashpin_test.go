package rostertree

import (
	"maps"
	"testing"
)

// The hash of a config that did not change stays what an earlier build
// recorded: these are the hashes the merge gave before it moved out of config.
//
// What it costs when this fails: a start's recorded hash no longer matches
// the roster's, so after an upgrade every agent reads as drifted and is due a
// restart, and nothing in its config changed.
func TestAConfigsHashIsTheOneEarlierBuildsGave(t *testing.T) {
	t.Parallel()
	base := func(more map[string]string) map[string]string {
		files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": ""}
		maps.Copy(files, more)
		return files
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"nothing set", base(nil), "49a915410e43"},
		{"lists set and left empty", base(map[string]string{
			"kinds/builder.toml": "deny = []\nallow = []\nmcp = []\nmcp_deny = []\nadd_dirs = []\n[runtime.claude]\nplugins_enabled = []\nskills_enabled = []\n",
			"skein.toml":         roster + "[runtime.claude]\nplugins = []\n"}), "609ea84b4d95"},
		{"every type at every level", base(map[string]string{
			"machine.toml":          "cap = 2\n[defaults]\ncontext_max = 400_000\ndeny = [\"Bash(rm -rf *)\"]\nmcp_deny = [\"notes\"]\n[defaults.env]\nTZ = \"UTC\"\n",
			"skein.toml":            roster + "[defaults]\nmodel = \"opus\"\nmcp = [\"github\", \"notes\"]\n[runtime.claude]\nchrome = false\nplugins = [\"p/a\"]\n",
			"kinds/builder.toml":    "context = 500_000\nmcp_strict = false\nstart = \"on-demand\"\nidle_timeout = \"30m\"\n",
			"agents/builder-2.toml": "priority = 3\ndeny = [\"Bash(skein status *)\"]\n[env]\nTZ = \"CET\"\n",
			"agents/builder-2.md":   "a card\n"}), "327081a50321"},
	} {
		if got := resolve(t, mustTree(t, c.files), "builder-2").Hash; got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	for name, want := range map[string]string{"hub": "2850a24de85e", "web-builder": "25f0006d25a4", "reviewer": "2f2107134950"} {
		if got := resolve(t, acme(t), name).Hash; got != want {
			t.Errorf("acme's %s: %s, want %s", name, got, want)
		}
	}
}
