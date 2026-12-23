package rostertree

import (
	"strings"
	"testing"
)

// A key a version took away is refused in each file that may hold it,
// naming the version and what to do: wake_window at every level, and the
// keys of skein.toml and a kind's file that nothing acted on.
//
// What it costs when this fails: a key that does nothing reads as set, and
// a person keeps tuning it.
func TestCheckRefusesARemovedKeyInEachFile(t *testing.T) {
	t.Parallel()
	base := map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
	for _, c := range []struct{ file, body, want string }{
		{"skein.toml", roster + "[defaults]\nwake_window = \"20s\"\n", "skein.toml:11: wake_window was removed in v0.4.0: nothing acted on it, so delete it"},
		{"kinds/builder.toml", "wake_window = \"0\"\n", "kinds/builder.toml:1: wake_window was removed in v0.4.0"},
		{"agents/builder-2.toml", "wake_window = \"5s\"\n", "agents/builder-2.toml:1: wake_window was removed in v0.4.0"},
		{"skein.toml", "standdown = \"stop\"\n" + roster, "skein.toml:1: standdown was removed in v0.4.0: no stand-down read it, so delete it"},
		{"skein.toml", roster + "[phases.build]\nrollout = false\n", "skein.toml:11: phases.<name>.rollout was removed in v0.4.0"},
		{"skein.toml", roster + "[record]\nclasses = { prompts = \"hash\" }\n", "skein.toml:11: record.classes was removed in v0.4.0"},
		{"skein.toml", roster + "[record]\nretention = { full = { for = \"400d\", then = \"hash\" } }\n", "skein.toml:11: record.retention was removed in v0.4.0"},
		{"kinds/builder.toml", "ttl = \"45m\"\n", "kinds/builder.toml:1: ttl was removed in v0.4.0: no throwaway was stopped at it, so delete it"},
	} {
		files := map[string]string{c.file: c.body}
		for k, v := range base {
			if k != c.file {
				files[k] = v
			}
		}
		_, err := tree(t, files)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: got %v, want %q", c.file, c.body, err, c.want)
		}
	}
}
