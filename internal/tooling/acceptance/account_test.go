package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// twoHomes is fleetMachine with cswap's fixture as the switcher (account 2,
// alias work, active) and machine.toml naming two homes of its own: office
// on account 1 and spare on none. The account guard is off, since the
// fixture's usage is read at a fixed time and would be stale here.
func twoHomes(t *testing.T) (root, office string, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	root, env, run = fleetMachine(t)
	cswap, err := filepath.Abs(filepath.Join("..", "..", "adapters", "account", "cswap", "testdata", "cswap"))
	if err != nil {
		t.Fatal(err)
	}
	env["SKEIN_CSWAP_DIR"] = cswap
	office, spare := clitest.SignedIn(t, t.TempDir()), clitest.SignedIn(t, t.TempDir())
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	body := "[accounts]\nhomes = [{ label = \"office\", dir = \"" + office + "\", account = \"1\" }, { label = \"spare\", dir = \"" + spare + "\" }]\n\n[guards]\naccount = false\n"
	if err := os.WriteFile(mt, enginetest.Machine(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return root, office, env, run
}

// sessionEnv is what the fake tmux was given with -e for session name.
func sessionEnv(t *testing.T, env map[string]string, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", name, "env"))
	if err != nil {
		t.Fatalf("no session %s: %v\n%s", name, err, calls(t, env))
	}
	return string(b)
}

// An agent pinned to a home in its own file starts in it: plan names the
// home and its account by label before anything starts, and the start
// hands tmux CLAUDE_CONFIG_DIR for that home. config show and doctor say
// the same, and none of the three prints the home's folder (R7).
//
// What it costs when this fails: an agent runs on an account nobody chose,
// or a person learns which only after it started.
func TestAPinnedAgentStartsInItsHome(t *testing.T) {
	t.Parallel()
	root, office, env, run := twoHomes(t)
	_ = os.MkdirAll(filepath.Join(root, "agents"), 0o700)
	if err := os.WriteFile(filepath.Join(root, "agents", "builder.toml"), []byte("account = \"office\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("fleet", "start", "-n")
	if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "would start      builder  declared, not running; fresh: it has no session yet  · home office (account-1)") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "show", "builder"); r.Code != 0 || !strings.Contains(r.Stdout, "office → office (account-1)") || !strings.Contains(r.Stdout, "agents/builder.toml:1") {
		t.Errorf("config show:\n%s", r.Out())
	}
	d := run("doctor")
	if !strings.Contains(d.Out(), "starts here") || !strings.Contains(d.Out(), "builder") {
		t.Errorf("doctor:\n%s", d.Out())
	}
	for _, out := range []string{r.Out(), d.Out()} {
		if strings.Contains(out, office) {
			t.Errorf("a home's folder is printed:\n%s", out)
		}
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if e := sessionEnv(t, env, "tidy_builder"); !strings.Contains(e, "CLAUDE_CONFIG_DIR="+office+"\n") {
		t.Errorf("the session's environment:\n%s", e)
	}
}

// An agent left to cswap (account unset) starts in the default home with
// CLAUDE_CONFIG_DIR unset, when skein's own is unset: the plan says the
// default home and cswap's active account, and the start sets nothing a
// second home could be read from.
//
// What it costs when this fails: an auto agent is pinned to a folder, so a
// cswap switch no longer moves it.
func TestAnAutoAgentStartsInTheDefaultHome(t *testing.T) {
	t.Parallel()
	_, _, env, run := twoHomes(t)
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = clitest.SignedIn(t, t.TempDir())
	r := run("fleet", "start", "-n")
	if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "would start      builder  declared, not running; fresh: it has no session yet  · home default (work)") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "show", "builder"); r.Code != 0 || !strings.Contains(r.Stdout, "auto → default (work)") || !strings.Contains(r.Stdout, "cswap active") {
		t.Errorf("config show:\n%s", r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if e := sessionEnv(t, env, "tidy_builder"); strings.Contains(e, "CLAUDE_CONFIG_DIR") {
		t.Errorf("an auto start set the home:\n%s", e)
	}
}

// start and run print the home and account each start runs on, as plan
// does: one agent's plan is the same plan.
//
// What it costs when this fails: start printed "home  (account unread)"
// beside plan's "home default (account-1)" in the second live trial,
// so a person could not tell from start which account it would
// spend, or whether cswap had been read at all.
func TestStartAndRunNameTheHomeAsPlanDoes(t *testing.T) {
	t.Parallel()
	_, _, env, run := twoHomes(t)
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = clitest.SignedIn(t, t.TempDir())
	want := "· home default (work)"
	if r := run("agent", "start", "builder", "--dry-run"); !strings.Contains(r.Out(), "would start      builder  declared, not running; fresh: it has no session yet  "+want) {
		t.Errorf("start: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "run", "reviewer", "--dry-run"); !strings.Contains(r.Out(), want) {
		t.Errorf("run: exit %d:\n%s", r.Code, r.Out())
	}
}

// A pin that names no home refuses the start and says so, in the plan
// before anything starts.
func TestAPinToNoHomeIsSaidInThePlan(t *testing.T) {
	t.Parallel()
	root, _, _, run := twoHomes(t)
	_ = os.MkdirAll(filepath.Join(root, "agents"), 0o700)
	_ = os.WriteFile(filepath.Join(root, "agents", "builder.toml"), []byte("account = \"ghost\"\n"), 0o600)
	if r := run("fleet", "start", "-n"); !strings.Contains(r.Out(), `home unread: no config home is that account: "ghost"`) {
		t.Errorf("plan:\n%s", r.Out())
	}
	if r := run("doctor"); !strings.Contains(r.Out(), "builder: no config home is that account") {
		t.Errorf("doctor:\n%s", r.Out())
	}
}

// fullAccounts points cswap at a switcher whose three accounts are all at
// 99% of the 5-hour window, read a minute ago, resetting in two hours.
func fullAccounts(t *testing.T, env map[string]string) {
	t.Helper()
	accountsAt(t, env, 99)
}

// accountsAt is fullAccounts with each account's five-hour window at pct, which resets in two
// hours.
func accountsAt(t *testing.T, env map[string]string, pct float64) {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", "adapters", "account", "cswap", "testdata", "cswap"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"sequence.json", "settings.json"} {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	five, week := now.Add(2*time.Hour).Format(time.RFC3339), now.Add(72*time.Hour).Format(time.RFC3339)
	acct := func(n int) string {
		return fmt.Sprintf(`"%d": {"email": "%s", "organizationUuid": "00000000-0000-4000-8000-0000000000a%d", "consecutiveFailures": 0, "lastError": null, "lastGood": {"five_hour": {"pct": %.1f, "resets_at": %q}, "seven_day": {"pct": 40.0, "resets_at": %q}}, "fetchedAt": %d}`,
			n, []string{"", "alex", "sam", "kim"}[n]+"@example.com", n, pct, five, week, now.Add(-time.Minute).Unix())
	}
	body := `{"schemaVersion": 2, "accounts": {` + acct(1) + "," + acct(2) + "," + acct(3) + `}}`
	if err := os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	env["SKEIN_CSWAP_DIR"] = dir
}

// A start held at the account's reserve runs when a person gives
// --past-limit, and its ledger line says so. An agent may not give it: it
// is refused whatever the account. Without the flag the same start is held.
//
// What it costs when this fails: a critical fix waits hours for a reset, or
// an agent lifts the limit for itself.
func TestPastLimitStartsAHeldAgentAndTheLedgerSaysSo(t *testing.T) {
	t.Parallel()
	_, _, env, run := twoHomes(t)
	fullAccounts(t, env)
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = clitest.SignedIn(t, t.TempDir())
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	if err := os.WriteFile(mt, enginetest.Machine("[guards]\naccount = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "start", "builder", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "limit, until") {
		t.Fatalf("held without the flag: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "x"
	if r := run("agent", "start", "builder", "--past-limit", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "--past-limit is a person's to give") {
		t.Errorf("an agent's flag: exit %d:\n%s", r.Code, r.Out())
	}
	delete(env, "SKEIN_AGENT")
	if r := run("agent", "start", "builder", "--past-limit", "--json", "--dry-run"); r.Code != 0 || !strings.Contains(r.Stdout, "past it by --past-limit") || !strings.Contains(r.Stdout, `"past_limit": true`) {
		t.Errorf("the dry run's plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder", "--past-limit", "--apply"); r.Code != 0 {
		t.Fatalf("with the flag: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder")); err != nil {
		t.Errorf("no session started: %v", err)
	}
	led := enginetest.Ledger(t, env, "tidy")
	var found bool
	for l := range strings.SplitSeq(led, "\n") {
		found = found || strings.Contains(l, `"action":"started"`) && strings.Contains(l, `"past_limit":true`)
	}
	if !found {
		t.Errorf("no started line with past_limit:\n%s", led)
	}
}

// --account on start puts the one start on that home, in the
// command's environment, and writes no file. A label that matches no home
// is refused, and so is an agent (SKEIN_AGENT) giving the flag.
//
// What it costs when this fails: a person's one-off account choice is
// ignored, or an agent picks the account it spends.
func TestAccountFlagPutsAStartOnThatHome(t *testing.T) {
	t.Parallel()
	_, office, env, run := twoHomes(t)
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = t.TempDir()
	if r := run("agent", "start", "builder", "--account", "ghost", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "no config home is that account") {
		t.Errorf("an unknown label: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "x"
	if r := run("agent", "start", "builder", "--account", "office", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "--account is a person's to give") {
		t.Errorf("an agent's flag: exit %d:\n%s", r.Code, r.Out())
	}
	delete(env, "SKEIN_AGENT")
	if r := run("agent", "start", "builder", "--account", "office", "--dry-run"); !strings.Contains(r.Out(), "· home office (account-1)") {
		t.Errorf("the dry run's plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder", "--account", "office", "--apply"); r.Code != 0 {
		t.Fatalf("start --account: exit %d:\n%s", r.Code, r.Out())
	}
	e := sessionEnv(t, env, "tidy_builder")
	if !strings.Contains(e, "CLAUDE_CONFIG_DIR="+office+"\n") || !strings.Contains(e, "SKEIN_ACCOUNT_BY=command\n") {
		t.Errorf("the session's environment:\n%s", e)
	}
}

// A start held at the account's reserve with --account keeps the
// account in its queue line, and the release round, with no flag, runs it on
// that home.
//
// What it costs when this fails: a queued start comes back on the roster's
// account after the wait.
func TestAQueuedAccountStartKeepsItsHomeThroughTheRelease(t *testing.T) {
	t.Parallel()
	_, office, env, run := twoHomes(t)
	fullAccounts(t, env)
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = t.TempDir()
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	body, err := os.ReadFile(mt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mt, []byte(strings.Replace(string(body), "account = false", "account = true", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "start", "builder", "--account", "office", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "starts on office: asked for with --account") {
		t.Fatalf("held at the reserve: exit %d:\n%s", r.Code, r.Out())
	}
	led := enginetest.Ledger(t, env, "tidy")
	if !strings.Contains(led, `"account":"office"`) {
		t.Errorf("the queue line does not keep the account:\n%s", led)
	}
	if r := run("agent", "start", "builder", "--past-limit", "--apply"); r.Code != 0 {
		t.Fatalf("the release: exit %d:\n%s", r.Code, r.Out())
	}
	if e := sessionEnv(t, env, "tidy_builder"); !strings.Contains(e, "CLAUDE_CONFIG_DIR="+office+"\n") {
		t.Errorf("the released start's environment:\n%s", e)
	}
}
