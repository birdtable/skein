package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
)

// A hub adopted from a session that runs in
// bypassPermissions, and a builder that reports to it in acceptEdits: plan
// and doctor say the hub's messages to the builder will be held, reading
// the hub's mode off its own transcript. With cross_session_inbound =
// "accept" on the builder, config show says where it came from and the
// warning is gone. Before the hub's transcript is there, its mode is
// unread, and said to be.
//
// What it costs when this fails: the operator's hub tasks its team and
// every message waits on a dialog in a session nobody is watching.
func TestAHubInBypassIsToldItsTeamHoldsItsMessages(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply")
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(b), `builder-1 = { kind = "builder", repo = "me/tidy" }`,
		"hub = { kind = \"lead\", repo = \"me/tidy\" }\nbuilder = { kind = \"builder\", reports_to = \"hub\", repo = \"me/tidy\" }", 1)
	src = regexp.MustCompile(`(?m)^cap\s*=.*$`).ReplaceAllString(src, "cap = 2")
	if err := os.WriteFile(roster, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	ops := t.TempDir()
	const sid = "cccccccc-1111-4111-8111-111111111111"
	list := fmt.Sprintf(`[{"sessionId":%q,"pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}]`, sid, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "import", "ops", "--as", "hub", "--dir", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); !strings.Contains(r.Out(), "warning: builder-1: hub's mode unread (no transcript of session "+sid+")") {
		t.Errorf("plan, no transcript: exit %d:\n%s", r.Code, r.Out())
	}
	tx := transcript.Path(env["CLAUDE_CONFIG_DIR"], ops, sid)
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","sessionId":%q,"cwd":%q,"permissionMode":"bypassPermissions","message":{"role":"user","content":"hello"}}`+"\n", sid, ops)
	if err := os.WriteFile(tx, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	held := "warning: builder-1: messages from hub will be held until a person approves (Claude holds messages across permission-mode classes: hub runs in bypassPermissions, builder-1 in acceptEdits); set cross_session_inbound = \"accept\" on builder-1"
	if r := run("fleet", "start", "-n"); !strings.Contains(r.Out(), held) {
		t.Errorf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n", "--json"); !strings.Contains(r.Stdout, `"warnings": [`) || !strings.Contains(r.Stdout, "messages from hub will be held") {
		t.Errorf("plan --json:\n%s", r.Out())
	}
	if r := run("doctor"); !strings.Contains(r.Out(), held) {
		t.Errorf("doctor: exit %d:\n%s", r.Code, r.Out())
	}

	agents := filepath.Join(dir, "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "builder-1.toml"), []byte("[runtime.claude]\ncross_session_inbound = \"accept\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "show", "builder-1"); r.Code != 0 || !regexp.MustCompile(`cross_session_inbound\s+accept\s+agents/builder-1\.toml:2`).MatchString(r.Out()) {
		t.Errorf("config show: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); strings.Contains(r.Out(), "will be held") || strings.Contains(r.Out(), "mode unread") {
		t.Errorf("plan, the builder-1 accepting: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("doctor"); strings.Contains(r.Out(), "will be held") {
		t.Errorf("doctor, the builder-1 accepting: exit %d:\n%s", r.Code, r.Out())
	}
	if err := os.WriteFile(filepath.Join(agents, "builder-1.toml"), []byte("inbound = \"accept\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "check"); r.Code == 0 || !strings.Contains(r.Out(), "inbound is now cross_session_inbound") {
		t.Errorf("check, the old name: exit %d:\n%s", r.Code, r.Out())
	}
}
