package config

import (
	"slices"
	"strings"
	"testing"
)

// A key nothing in this version acts on is named by check, with its file,
// its line and what is to act on it, in each file that may hold one: the
// roster's [budgets] and a kind's budget. The tree loads past it.
//
// What it costs when this fails: a person sets a budget, sees check pass,
// and waits for a warning this version never gives.
func TestCheckNamesEveryInertKeyInEachFile(t *testing.T) {
	t.Parallel()
	base := map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
	for _, c := range []struct{ file, body, want string }{
		{"skein.toml", roster + "[budgets]\nper_run = { tokens = 2_000_000 }\n", "skein.toml:11: budgets.per_run is read and nothing acts on it in this version"},
		{"skein.toml", roster + "[budgets.per_item]\ntokens = 500_000\n", "skein.toml:10: budgets.per_item is read and nothing acts on it in this version"},
		{"skein.toml", roster + "[budgets]\nper_week = { tokens = 1 }\n", "skein.toml:11: budgets.per_week is not a key skein knows"},
		{"kinds/builder.toml", "budget = { per_item = { tokens = 500_000 } }\n", "kinds/builder.toml:1: budget.per_item is read and nothing acts on it in this version"},
		{"skein.toml", "standdown = \"stop\"\n" + roster, "skein.toml:1: standdown is read and nothing acts on it in this version"},
		{"skein.toml", roster + "[phases.build]\nrollout = false\n", "skein.toml:11: phases.<name>.rollout is read and nothing acts on it in this version"},
		{"skein.toml", roster + "[record]\nclasses = { prompts = \"hash\" }\n", "skein.toml:11: record.classes is read and nothing acts on it in this version"},
		{"skein.toml", roster + "[record]\nretention = { full = { for = \"400d\", then = \"hash\" } }\n", "skein.toml:11: record.retention is read and nothing acts on it in this version"},
		{"kinds/builder.toml", "ttl = \"45m\"\n", "kinds/builder.toml:1: ttl is read and nothing acts on it in this version"},
	} {
		files := map[string]string{c.file: c.body}
		for k, v := range base {
			if k != c.file {
				files[k] = v
			}
		}
		tr, err := tree(t, files)
		if err != nil {
			t.Errorf("%s with %q: refused: %v", c.file, c.body, err)
			continue
		}
		var got []string
		for _, w := range tr.Warnings() {
			got = append(got, w.String())
		}
		if !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, c.want) }) {
			t.Errorf("%s with %q: warned %q, want %q", c.file, c.body, got, c.want)
		}
	}
}

// A key a version took away is refused in each file that may hold it,
// naming the version and what to do: wake_window at every level, [budgets]'
// skein_overhead and a budget's mode.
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
		{"skein.toml", roster + "[budgets]\nskein_overhead = { tokens_share = 0.03 }\n", "skein.toml:11: budgets.skein_overhead was removed in v0.4.0"},
		{"skein.toml", roster + "[budgets]\nper_run = { tokens = 1, mode = \"refuse\" }\n", "budgets.per_run.mode was removed in v0.4.0: a budget warns and never stops a run"},
		{"kinds/builder.toml", "budget = { per_item = { tokens = 1, mode = \"refuse\" } }\n", "kinds/builder.toml:1: budget.per_item.mode was removed in v0.4.0"},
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
