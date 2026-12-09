package acceptance

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fullAutoAccountDialog: the switcher moves the default home's login to
// another account between two starts of builder, so a resume would meet
// Claude's "This session belongs to another account" dialog. Through the
// real binary, with the session bound by its own SessionStart hook: the
// default, fresh, starts it fresh with its brief; account_dialog = resume
// resumes it with Claude's own switch on its environment; report resumes it
// without, and its lead is told through its inbox, naming it and its kind.
// Nothing reaches a person in any of the three.
func fullAutoAccountDialog(t *testing.T) {
	t.Parallel()
	for _, dialog := range []string{"resume", "report"} {
		t.Run(dialog, func(t *testing.T) {
			t.Parallel()
			accountDialogTo(t, dialog)
		})
	}
}

// switchedMachine is a fleet machine with a team of two in tidy, builder
// reporting to lead, and a copy of cswap's fixture as the switcher, whose
// active account (2, alias work) the case may move.
func switchedMachine(t *testing.T) (dir string, env map[string]string, run func(args ...string) clitest.Result, cswap string) {
	t.Helper()
	dir, env, run = fleetMachine(t)
	// cswap's fixture, copied so its active account can move: 2, alias work, first
	cswap = isolate.TempDir(t)
	fixture, err := filepath.Abs(filepath.Join("..", "..", "adapters", "account", "cswap", "testdata", "cswap"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(cswap, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	env["SKEIN_CSWAP_DIR"] = cswap
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	if err := os.WriteFile(mt, enginetest.Machine("[guards]\naccount = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--team", "2", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "lead"))
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return dir, env, run, cswap
}

// boundOnWork has builder's session, started on account work, bound by its
// own SessionStart hook, in the environment its start gave it, and gives it
// a turn.
func boundOnWork(t *testing.T, env map[string]string, folder string) {
	t.Helper()
	// the session's own SessionStart, in the environment its start gave it, binds it on account work
	hook := map[string]string{"CLAUDE_PID": ""}
	maps.Copy(hook, env)
	for line := range strings.Lines(sessionEnv(t, env, "tidy_builder")) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.HasPrefix(k, "SKEIN_") {
			hook[k] = v
		}
	}
	if hook["SKEIN_ACCOUNT"] != "work" {
		t.Fatalf("builder started on account %q, want work, the switcher's active one", hook["SKEIN_ACCOUNT"])
	}
	b, err := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "launch.json"))
	var launched struct{ Session string }
	if err != nil || json.Unmarshal(b, &launched) != nil || launched.Session == "" {
		t.Fatalf("builder's launch: %v %s", err, b)
	}
	if r := clitest.RunStdin(t, folder, hook, `{"session_id":"`+launched.Session+`","source":"startup"}`, "hook", "claude", "SessionStart"); r.Code != 0 {
		t.Fatalf("hook claude SessionStart: exit %d:\n%s", r.Code, r.Out())
	}
	hadATurn(t, env, "tidy", "builder", folder)
}

// accountDialogTo is fullAutoAccountDialog on a machine of its own, for
// account_dialog = dialog: a resumed session is not one the fake claude's
// list holds, so it would not settle to a second stop.
func accountDialogTo(t *testing.T, dialog string) {
	t.Helper()
	dir, env, run, cswap := switchedMachine(t)
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	boundOnWork(t, env, filepath.Join(agents, "builder"))
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("stop", "builder", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop builder: exit %d:\n%s", r.Code, r.Out())
	}
	// the switcher moves the default home's login to account 1
	seq := filepath.Join(cswap, "sequence.json")
	body, err := os.ReadFile(seq)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seq, []byte(strings.Replace(string(body), `"activeAccountNumber": 2`, `"activeAccountNumber": 1`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("start", "builder"); r.Code != 0 || !strings.Contains(r.Out(), "fresh: its session ran on account work and this start runs on ") {
		t.Fatalf("the default on another account: exit %d, want a fresh start that says why:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	plain, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, []byte(strings.Replace(string(plain), "[agents]", "[defaults]\naccount_dialog = \""+dialog+"\"\n\n[agents]", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("start", "builder", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "(account_dialog = "+dialog+")") || !strings.Contains(calls(t, env), "--resume") {
		t.Fatalf("account_dialog = %s: exit %d, want a resume that says why:\n%s\n%s", dialog, r.Code, r.Out(), calls(t, env))
	}
	past := strings.Contains(sessionEnv(t, env, "tidy_builder"), "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1")
	told := enginetest.Inbox(t, env, "tidy", "lead")
	switch {
	case dialog == "resume" && (!past || told != ""):
		t.Errorf("a resume past the dialog: Claude's switch %v, the lead told %q", past, told)
	case dialog == "report" && (past || !strings.Contains(told, "builder (kind builder) was resumed into the runtime's dialog asking whether to resume account work's session")):
		t.Errorf("a resume into the dialog: Claude's switch %v, the lead told %q", past, told)
	}
}
