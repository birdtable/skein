package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
	acmeset "github.com/birdtable/skein/internal/tooling/fixtures"
)

// The classes: a key every runtime has or can lack is in the
// core's schema; a key only Claude has belongs in [runtime.claude]; the
// answer's own frame is no kind key; and a key 11.4 places in neither list
// is shown as such, for the plan to place.
const (
	neutral  = "neutral"
	claude   = "claude"
	frame    = "frame"
	unplaced = "unplaced"
)

// A keyClass is one top-level key of config show --json: its toml name and
// its class under 11.4.
type keyClass struct{ json, toml, class string }

// neutralKeys is the split over every top-level key Effective can print.
// A key the answer gains must be added here, in one class, before the test
// passes: that is the choice this table makes someone take.
var neutralKeys = []keyClass{
	{"kind", "kind", neutral},
	{"runtime", "runtime", neutral},
	{"launcher", "launcher", neutral},
	{"model", "model", neutral},
	{"effort", "effort", neutral},
	{"context", "context", neutral},
	{"contextMax", "context_max", neutral},
	{"subagentModel", "subagent_model", neutral},
	{"allow", "allow", neutral},
	{"deny", "deny", neutral},
	{"mcp", "mcp", neutral},
	{"mcpStrict", "mcp_strict", neutral},
	{"mcpDeny", "mcp_deny", neutral},
	{"start", "start", neutral},
	{"idleTimeout", "idle_timeout", neutral},
	{"parkAfter", "park_after", neutral},
	{"resumeMax", "resume_max", neutral},
	{"account", "account", neutral},
	{"limits", "cap, max, worktree", neutral},
	{"instructions", "card", neutral},
	{"permissionMode", "permission_mode", claude},
	{"remoteControl", "remote_control", claude},
	{"chrome", "chrome", claude},
	{"inbound", "cross_session_inbound", claude},
	{"plugins", "plugins", claude},
	{"schema", "-", frame},
	{"project", "project", frame},
	{"agent", "-", frame},
	{"skein", "skein", frame},
	{"summary", "summary", frame},
	{"hash", "-", frame},
	{"sources", "-", frame},
	{"notes", "-", frame},
	{"unread", "-", frame},
	{"status", "-", frame},
	{"upSince", "-", frame},
	{"log", "-", frame},
	{"addDirs", "add_dirs", unplaced},
	{"accountResume", "account_resume", unplaced},
	{"accountDialog", "account_dialog", unplaced},
	{"priority", "priority", unplaced},
	{"idleNoticeAfter", "idle_notice_after", unplaced},
	{"startPrompt", "start_prompt", unplaced},
	{"env", "env", unplaced},
	{"messageMax", "message_max", unplaced},
}

// The neutral key set, as a table in testdata/neutral-keys.golden,
// over what config show --json prints for an acme builder (web-builder, kind
// builder): every top-level key is in one class, and a key only Claude has is
// never in the neutral list. A Claude key still at the top level says so,
// owed to [runtime.claude] (11.4; deprecate.Moved), until the move
// takes it out.
//
// What it costs when this fails: a key only Claude has is added to the core's
// schema by accident, and the core names a vendor (12.1 principle 10); or a
// key the answer gained is in no class, and nobody chose where it lives.
func TestNeutralKeySet(t *testing.T) {
	t.Parallel()
	// A home of its own: the serial acme test runs on acmeset.ConfigHome(), and
	// two cases on one folder fail the side-by-side check (#823).
	home := t.TempDir()
	if err := os.CopyFS(home, os.DirFS(acmeset.ConfigHome())); err != nil {
		t.Fatalf("copy acme's config home: %v", err)
	}
	env := map[string]string{"XDG_CONFIG_HOME": home, "XDG_STATE_HOME": t.TempDir()}
	r := clitest.Run(t, env, "agent", "show", "web-builder", "--json", "--file", acmeset.Roster("acme"))
	if r.Code != 0 {
		t.Fatalf("config show web-builder --json: exit %d\n%s", r.Code, r.Stderr)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(banner.ReplaceAllString(r.Stdout, "")), &top); err != nil {
		t.Fatalf("config show --json is no object: %v\n%s", err, r.Stdout)
	}
	seen := map[string]bool{}
	for _, k := range neutralKeys {
		if seen[k.json] {
			t.Errorf("%s is in the table twice: one key, one class", k.json)
		}
		seen[k.json] = true
	}
	for k := range top {
		if !seen[k] {
			t.Errorf("config show --json prints %s, which the table places in no class: add it to neutralKeys", k)
		}
	}
	got := neutralTable(top)
	p := filepath.Join("testdata", "neutral-keys.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: SKEIN_GOLDEN=write go test -tags acceptance -run TestNeutralKeySet writes it", err)
	}
	if string(want) != got {
		t.Errorf("%s is not the split over what the binary prints now, first at line %d (SKEIN_GOLDEN=write writes it again):\n--- got\n%s\n--- want\n%s", p, firstDiff(string(want), got), got, want)
	}
}

// neutralTable is the golden: each class's keys in the table's order, the
// toml name, and whether config show --json prints it at the top level.
func neutralTable(top map[string]json.RawMessage) string {
	var b strings.Builder
	b.WriteString("# skein agent show web-builder --json (acme, kind builder).\n")
	b.WriteString("# class     json key         toml key                 top level\n")
	for _, class := range []string{neutral, claude, frame, unplaced} {
		for _, k := range neutralKeys {
			if k.class != class {
				continue
			}
			at := "no"
			if _, ok := top[k.json]; ok {
				at = "yes"
				if class == claude {
					at += ", owed to [runtime.claude]"
				}
			}
			fmt.Fprintf(&b, "%-10s  %-15s  %-23s  %s\n", k.class, k.json, k.toml, at)
		}
	}
	var claudeKeys []string
	for _, k := range neutralKeys {
		if k.class == claude {
			claudeKeys = append(claudeKeys, k.toml)
		}
	}
	slices.Sort(claudeKeys)
	fmt.Fprintf(&b, "# only Claude has: %s\n", strings.Join(claudeKeys, ", "))
	return b.String()
}
