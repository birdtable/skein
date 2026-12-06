package codex

import (
	"strconv"
	"strings"
	"testing"
)

// TestConfig is #2346's gate: [runtime.codex]'s two guard keys take only
// codex's values, a near miss of either is refused and any other unknown key
// is read past with the nearest key named, and the old single-string form
// beside the table is one finding naming the `use` form.
//
// What it costs when this fails: a session starts in a sandbox or with an
// approval policy the roster did not mean, because a misspelt guard key was
// warned of and ignored, or any string was passed to codex (R9).
func TestConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		want      Config
		warns     []string // each "line: message"
		refused   []string // substrings of the error, all required
	}{
		{name: "the documented values",
			src:  "[runtime]\nuse = \"codex\"\n[runtime.codex]\nsandbox_mode = \"workspace-write\"\napproval_policy = \"on-request\"\n",
			want: Config{SandboxMode: "workspace-write", ApprovalPolicy: "on-request"}},
		{name: "granular approval is a table",
			src:  "[runtime.codex]\n[runtime.codex.approval_policy]\nrules = true\n",
			want: Config{ApprovalPolicy: "granular"}},
		{name: "underscores in a value are refused with the right one",
			src:     "[runtime.codex]\nsandbox_mode = \"workspace_write\"\n",
			refused: []string{"f.toml:2:", "Did you mean workspace-write?"}},
		{name: "any other string is refused",
			src:     "[runtime.codex]\napproval_policy = \"whenever\"\n",
			refused: []string{"f.toml:2:", "approval_policy", "on-request"}},
		{name: "a value that is not a string is refused",
			src:     "[runtime.codex]\nsandbox_mode = 3\n",
			refused: []string{"f.toml:2:", "sandbox_mode is 3"}},
		{name: "a near miss of a guard key is refused",
			src:     "[runtime.codex]\nsandbox_mod = \"read-only\"\n",
			refused: []string{"f.toml:2:", "sandbox_mod is not a key of [runtime.codex]", "Did you mean sandbox_mode?"}},
		{name: "a near miss of the other guard key is refused",
			src:     "[runtime.codex]\napproval_polcy = \"never\"\n",
			refused: []string{"approval_polcy", "Did you mean approval_policy?"}},
		{name: "an unknown key is a warning",
			src:   "[runtime.codex]\nsandbox_mode = \"read-only\"\nprofile = \"o3\"\n",
			want:  Config{SandboxMode: "read-only"},
			warns: []string{"3: profile is not a key of [runtime.codex]"}},
		{name: "the string form beside the table is one finding",
			src:     "runtime = \"codex\"\n\n[runtime.codex]\nsandbox_mode = \"read-only\"\n",
			refused: []string{"f.toml:1:", `[runtime] use = "codex"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, warns, err := ParseConfig("f.toml", []byte(c.src))
			if len(c.refused) > 0 {
				if err == nil {
					t.Fatalf("accepted, want a refusal naming %q", c.refused)
				}
				for _, s := range c.refused {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("refusal %q lacks %q", err, s)
					}
				}
				if strings.Count(err.Error(), "\n") != 0 {
					t.Errorf("want one finding, got:\n%v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("Config = %+v, want %+v", got, c.want)
			}
			var lines []string
			for _, w := range warns {
				lines = append(lines, itoa(w.Line)+": "+w.Msg)
			}
			if strings.Join(lines, "|") != strings.Join(c.warns, "|") {
				t.Errorf("warnings = %q, want %q", lines, c.warns)
			}
		})
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
