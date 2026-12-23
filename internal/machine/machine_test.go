package machine

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func TestMachineTomlIsReadAndATypoRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "machine.toml")
	if _, err := ReadConfig(path); !errors.Is(err, ErrNoConfig) {
		t.Errorf("no file: %v", err)
	}
	_ = os.WriteFile(path, []byte("cap = 12\n\n[profiles.mini]\nram = \"64G\"\ncores = 10\nreserve = \"12G\"\nheadroom = 0.15\nswap = \"none\"\n"), 0o600)
	c, err := ReadConfig(path)
	if err != nil || *c.Cap != 12 || c.Profiles["mini"].RAM != "64G" || *c.Profiles["mini"].Cores != 10 {
		t.Errorf("%+v %v", c, err)
	}
	_ = os.WriteFile(path, []byte("cpa = 12\n"), 0o600)
	if c, err := ReadConfig(path); err != nil || len(c.Unknown) != 1 || !strings.Contains(c.Unknown[0].Msg, "cpa is not a key") {
		t.Errorf("a typo, warned: %+v %v", c.Unknown, err)
	}
	_ = os.WriteFile(path, []byte("lockd = [\"cap\"]\n"), 0o600)
	if _, err := ReadConfig(path); err == nil || !strings.Contains(err.Error(), "lockd is not a key skein knows") {
		t.Errorf("a typo in the security class: %v", err)
	}
	_ = os.WriteFile(path, []byte("cap = \n"), 0o600)
	if _, err := ReadConfig(path); err == nil {
		t.Error("a broken file read")
	}
	if p, _ := ConfigPath(paths.Dirs{Config: "/cfg/skein"}); p != filepath.FromSlash("/cfg/skein/machine.toml") {
		t.Error(p)
	}
	if p, err := ConfigPath(paths.Dirs{}); err == nil {
		t.Errorf("no config folder named: %q", p)
	}
}

func TestSizesReadAsPeopleWriteThem(t *testing.T) {
	for in, want := range map[string]int64{"64G": 64 << 30, "12GB": 12 << 30, "512M": 512 << 20, "1.5G": 3 << 29, "2T": 2 << 40, "4K": 4096, "1000": 1000, "8 GiB": 8 << 30} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "lots", "-1G", "G"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("%q read as a size", bad)
		}
	}
}

// [accounts], [guards] and [view] read as written; a home without a label or
// a dir, or a label twice, is refused; the account guard is on unless a
// person turned it off.
func TestTheAccountsAndGuardsRead(t *testing.T) {
	c, err := ParseConfig("machine.toml", []byte(`
[accounts]
homes = [{ label = "work", dir = "~/.claude-work" }, { label = "spare", dir = "/x", account = "2" }]
[guards]
account = false
[view]
hosts = ["box.example.com"]
`))
	if err != nil || len(c.Accounts.Homes) != 2 || c.Accounts.Homes[1].Account != "2" || c.Guards.AccountGuard() || c.View.Hosts[0] != "box.example.com" {
		t.Fatalf("%+v %v", c, err)
	}
	if (Guards{}).AccountGuard() != true {
		t.Error("an unset guard is off")
	}
	for _, bad := range []string{`[accounts]` + "\n" + `homes = [{ label = "w" }]`, `[accounts]` + "\n" + `homes = [{ label = "w", dir = "/a" }, { label = "w", dir = "/b" }]`, "[guards]\nmemory = true"} {
		if _, err := ParseConfig("machine.toml", []byte(bad)); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}

// [accounts.scoped] reads as a model-to-window map, one window may serve two
// models, and a home labelled "scoped" in [accounts.homes] is a home as
// before; a file with no table reads a nil map. An empty model or window
// name is refused with its key, and so is a window that is not a string or
// a misspelt table, [accounts] being in the security class.
//
// What it costs when this fails: the account guard weighs no model's own
// weekly window, or one read from an empty name, and a start goes ahead on an
// account whose model's week is spent.
func TestTheScopedMapReads(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte(`
[[accounts.homes]]
label = "scoped"
dir = "/x"
[accounts.scoped]
"model-large" = "Large"
model-mid = "Large"
`))
	if err != nil || len(c.Accounts.Scoped) != 2 || c.Accounts.Scoped["model-large"] != "Large" || c.Accounts.Scoped["model-mid"] != "Large" {
		t.Fatalf("%+v %v", c.Accounts, err)
	}
	if len(c.Accounts.Homes) != 1 || c.Accounts.Homes[0].Label != "scoped" || c.Accounts.Homes[0].Dir != "/x" {
		t.Errorf("the home labelled scoped: %+v", c.Accounts.Homes)
	}
	if c, err := ParseConfig("machine.toml", []byte("[accounts]\nhomes = [{ label = \"w\", dir = \"/x\" }]\n")); err != nil || c.Accounts.Scoped != nil {
		t.Errorf("no [accounts.scoped]: %+v %v", c.Accounts.Scoped, err)
	}
	for bad, want := range map[string]string{
		`"" = "Large"`:        "accounts.scoped: a model's name is empty",
		`" " = "Large"`:       "accounts.scoped: a model's name is empty",
		`model-mid = ""`:      `accounts.scoped."model-mid": the window's name is empty`,
		`model-mid = 3`:       "accounts.scoped.model-mid",
		"[accounts.scope]\nx": "accounts.scope",
	} {
		file := "[accounts.scoped]\n" + bad
		if strings.HasPrefix(bad, "[") {
			file = bad + ` = "Large"`
		}
		_, err := ParseConfig("machine.toml", []byte(file))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", file, err, want)
		}
	}
}

// [accounts] approve_moves is consent to share a session's history across the
// machine's accounts, so it is off unless machine.toml says true, and a value
// that is not a boolean is refused.
//
// What it costs when this fails: skein approves account moves in Claude's own
// file on a machine whose owner never said yes.
func TestApproveMovesIsOffUnlessSet(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]bool{"": false, "[accounts]\n": false, "[accounts]\napprove_moves = false\n": false, "[accounts]\napprove_moves = true\n": true} {
		c, err := ParseConfig("machine.toml", []byte(file))
		if err != nil || c.Accounts.ApprovesMoves() != want {
			t.Errorf("%q: approves %v, want %v (%v)", file, c.Accounts.ApprovesMoves(), want, err)
		}
	}
	if _, err := ParseConfig("machine.toml", []byte("[accounts]\napprove_moves = \"yes\"\n")); err == nil {
		t.Error(`approve_moves = "yes" was read`)
	}
}

// FuzzParseConfig: whatever machine.toml holds, it is a config or an error,
// never a panic.
func FuzzParseConfig(f *testing.F) {
	f.Add([]byte("[launcher]\nkind = \"ssh\"\nhost = \"box\"\n"))
	f.Add([]byte("cap = 4\n[profiles.mini]\nram = \"64G\"\n[accounts]\nhomes = [{ label = \"w\", dir = \"/x\" }]\n"))
	f.Add([]byte("[guards]\naccount = 1\n"))
	f.Add([]byte("cap = 1e999\n[[accounts.homes]]\n"))
	f.Add([]byte("[floor]\nwrite = true\n"))
	f.Add([]byte("[disk]\nwatch = [\"/var/cache\", \"\", 3]\n"))
	f.Add([]byte("[jobs.t]\nslots = 1\nexamples = [\"make race\", \"\"]\n"))
	f.Add([]byte("[push]\ngate = \"light\"\nhosted = [\"new-tests\", \"\"]\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := ParseConfig("machine.toml", b)
		if err != nil {
			return
		}
		for _, h := range c.Accounts.Homes {
			if h.Label == "" || h.Dir == "" {
				t.Fatalf("an empty home was read: %+v", h)
			}
		}
	})
}

// [memory], [jobs] and [defaults] read, and a broken threshold or slot is
// refused with its key: a misspelt guard must never be off.
func TestTheGuardsTablesReadAndCheck(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "machine.toml")
	ok := "[memory]\navailable = \"6G\"\npressure = \"warn\"\n[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test*)\"]\n[defaults]\ncontext_max = 400_000\n[guards]\naccount_reserve = 70\n"
	if err := os.WriteFile(p, []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := ReadConfig(p)
	if err != nil || c.Memory.Available != "6G" || c.Jobs["heavy-test"].Slots != 1 || c.Defaults["context_max"] != int64(400_000) ||
		c.Guards.AccountReserve == nil || *c.Guards.AccountReserve != 70 {
		t.Fatalf("%+v %v", c, err)
	}
	// A job with no commands is taken only through skein job, as make check
	// takes [jobs.check]: it reads, where it once made the whole file
	// unreadable and refused every start.
	if err := os.WriteFile(p, []byte("[jobs.check]\nslots = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := ReadConfig(p); err != nil || c.Jobs["check"].Slots != 2 || len(c.Jobs["check"].Commands) != 0 {
		t.Errorf("a job with no commands: %+v %v", c.Jobs, err)
	}
	for body, want := range map[string]string{
		"[memory]\navailable = \"lots\"\n":          `memory.available: "lots" is not a size`,
		"[memory]\nper_agent = \"lots\"\n":          `memory.per_agent: "lots" is not a size`,
		"[memory]\nfloor_fraction = 1.5\n":          "memory.floor_fraction 1.5 is not between 0 and 1",
		"[memory]\nagents_per_core = -1\n":          "memory.agents_per_core -1 is below 0",
		"[disk]\navailable = \"lots\"\n":            `disk.available: "lots" is not a size`,
		"[disk]\nscratch_days = 0\n":                "disk.scratch_days is 0, and scratch is kept at least 1 day",
		"[disk]\nstore_growth = \"lots\"\n":         `disk.store_growth: "lots" is not a size`,
		"[disk]\nwatch = [\"cache\"]\n":             `disk.watch "cache" is not an absolute path`,
		"[disk]\nprune_every = \"daily\"\n":         `disk.prune_every "daily" is not a time like 24h`,
		"[disk]\nprune_floor_every = \"0s\"\n":      `disk.prune_floor_every "0s" is not a time like 24h`,
		"[jobs.t]\nslots = 0\ncommands = [\"x\"]\n": "jobs.t: slots is 0",
		"[guards]\naccount_threshold = 70\n":        "guards.account_threshold was removed in v0.1.3; use account_reserve",
		"[guards]\naccount_reserve = 0\n":           "guards.account_reserve is 0",
		"[guards]\naccount_reserve = 120\n":         "guards.account_reserve is 120",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadConfig(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A key of the worker process a fleet no longer has is read past, each with
// one warning at its line, and the file it is in stays in force: the guards,
// the accounts and the Engine's own keys beside it.
//
// What it costs when this fails: an update leaves a machine with no account
// guard, no job slots and no launcher over a tuning key that does nothing.
func TestAWorkersKeyIsReadPastAndTheRestStands(t *testing.T) {
	t.Parallel()
	body := "[guards]\naccount_reserve = 80\n\n[engine]\nworker_memory = \"1G\"\nrest_after = \"2h\"\nworker_gc = 50\nworker_profile = \"/tmp/p\"\n\n" +
		"[[accounts.homes]]\nlabel = \"work\"\ndir = \"~/.claude-work\"\n"
	c, err := ParseConfig("machine.toml", []byte(body))
	if err != nil {
		t.Fatalf("the file is refused whole: %v", err)
	}
	if r := c.Guards.AccountReserve; r == nil || *r != 80 || len(c.Accounts.Homes) != 1 || c.Accounts.Homes[0].Label != "work" || c.Engine.RestAfter != "2h" {
		t.Errorf("what stands beside the keys is not in force: %+v %+v %+v", c.Guards, c.Accounts, c.Engine)
	}
	var got []string
	for _, u := range c.Unknown {
		got = append(got, fmt.Sprintf("%d: %s", u.Line, u.Msg))
	}
	const why = " does nothing any more: a fleet's rounds run inside the Engine. Delete the line."
	if want := []string{"5: engine.worker_memory" + why, "7: engine.worker_gc" + why, "8: engine.worker_profile" + why}; !slices.Equal(got, want) {
		t.Errorf("the warnings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A [jobs.<name>] takes an except list of patterns, read as they are
// written; one on a job with no commands leaves out of nothing and is
// refused, naming the job, and a misspelt key is not read as it.
func TestAJobsExceptKeyReadsAndChecks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "machine.toml")
	body := "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\nexcept = [\"Bash(npm run gates:fast*)\"]\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := ReadConfig(p)
	if j := c.Jobs["heavy-test"]; err != nil || len(j.Except) != 1 || j.Except[0] != "Bash(npm run gates:fast*)" {
		t.Fatalf("except was not read: %+v %v", c.Jobs, err)
	}
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\nexcept = [\"Bash(x*)\"]\n": "jobs.t: except leaves out of commands, and the job has none",
		"[jobs.t]\nslots = 1\nstall_after = \"soon\"\n":  "jobs.t.stall_after \"soon\" is not a time like 30m",
		"[jobs.t]\nslots = 1\nstall_after = \"-5m\"\n":   "jobs.t.stall_after \"-5m\" is not a time like 30m",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadConfig(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A [jobs.<name>] takes an examples list, the command lines check and
// doctor test its rules on, read as written; a blank or multi-line one is
// no line a person types and is refused, naming the job.
func TestAJobsExamplesKeyReadsAndChecks(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte("[jobs.heavy-test]\nslots = 1\nexamples = [\"npm run gates\", \"make race\"]\n"))
	if j := c.Jobs["heavy-test"]; err != nil || len(j.Examples) != 2 || j.Examples[1] != "make race" {
		t.Fatalf("examples were not read: %+v %v", c.Jobs, err)
	}
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\nexamples = [\"  \"]\n":              `jobs.t.examples: "  " is not one command line`,
		"[jobs.t]\nslots = 1\nexamples = [\"make a\\nmake b\"]\n": `jobs.t.examples: "make a\nmake b" is not one command line`,
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A [jobs] commands or except entry that is no Bash(...) rule matches
// nothing, so a slot the person meant to hold is left free: machine.toml
// refuses it, naming the entry and the rule it likely meant.
func TestAJobPatternThatIsNoBashRuleIsRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\ncommands = [\"make race*\"]\n":                         `jobs.t.commands: "make race*" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(make race*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"bash(make race*)\"]\n":                   `jobs.t.commands: "bash(make race*)" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(make race*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"Bash(x*)\"]\nexcept = [\"Bash(x:y*\"]\n": `jobs.t.except: "Bash(x:y*" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(x:y*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"Bash()\"]\n":                             `jobs.t.commands: "Bash()" holds no command, so it matches nothing`,
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
	if _, err := ParseConfig("machine.toml", []byte("[jobs.t]\nslots = 1\ncommands = [\"Bash(make race*)\", \"Bash(npm run gates:*)\"]\nexcept = [\"Bash(npm run gates:fast)\"]\n")); err != nil {
		t.Errorf("Bash rules are what a job takes: %v", err)
	}
}

// [notify] takes a topic URL the person runs and two times, and refuses
// ntfy.sh's public server, a login in the URL, and a time that is no time
// (the design of unattended runs).
func TestNotifyIsChecked(t *testing.T) {
	c, err := ParseConfig("machine.toml", []byte("[notify]\nntfy = \"https://box.example.com/skein\"\nstall_after = \"20m\"\n"))
	if err != nil || c.Notify.Ntfy == "" {
		t.Fatal(err)
	}
	if s, w := c.Notify.Durations(); s.Minutes() != 20 || w.Minutes() != 10 {
		t.Errorf("%v %v", s, w)
	}
	if c.Notify.HeldDuration().Minutes() != 5 {
		t.Error("held_after defaults to 5m")
	}
	if h, err := ParseConfig("machine.toml", []byte("[notify]\nheld_after = \"2m\"\n")); err != nil || h.Notify.HeldDuration().Minutes() != 2 {
		t.Errorf("held_after: %v", err)
	}
	if _, err := ParseConfig("machine.toml", []byte("[notify]\nheld_after = \"soon\"\n")); err == nil {
		t.Error("held_after that is no time")
	}
	if c.Notify.QuietDuration() != 30*time.Minute {
		t.Error("quiet_after defaults to 30m")
	}
	if q, err := ParseConfig("machine.toml", []byte("[notify]\nquiet_after = \"45m\"\n")); err != nil || q.Notify.QuietDuration() != 45*time.Minute {
		t.Errorf("quiet_after: %v", err)
	}
	if _, err := ParseConfig("machine.toml", []byte("[notify]\nquiet_after = \"soon\"\n")); err == nil {
		t.Error("quiet_after that is no time")
	}
	var none *Notify
	if none.QuietDuration() != 30*time.Minute {
		t.Error("quiet_after's default with no [notify]")
	}
	if s, w := none.Durations(); s.Minutes() != 15 || w.Minutes() != 10 {
		t.Error("the defaults")
	}
	for _, bad := range []string{
		"ntfy = \"https://ntfy.sh/skein\"",
		"ntfy = \"https://me:pw@box.example.com/skein\"",
		"ntfy = \"box.example.com\"",
		"ntfy = \"https://box.example.com/\"",
		"wait_after = \"soon\"",
	} {
		if _, err := ParseConfig("machine.toml", []byte("[notify]\n"+bad+"\n")); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}

// A failed turn is continued after turn_retry_gap, turn_retries times in a
// row, 2m and 3 when unset, and a limited one limit_resume_after past its
// reset, 5m when unset; 0 continues none, and a time that is no time or a
// count below 0 is refused by name.
func TestTurnRetriesAreChecked(t *testing.T) {
	t.Parallel()
	var none *Notify
	if g, n, r := none.RetryGapDuration(), none.RetryCount(), none.ResumeAfterDuration(); g != 2*time.Minute || n != 3 || r != 5*time.Minute {
		t.Errorf("the defaults: %v %d %v", g, n, r)
	}
	c, err := ParseConfig("machine.toml", []byte("[notify]\nturn_retry_gap = \"30s\"\nturn_retries = 0\nlimit_resume_after = \"1m\"\n"))
	if g, n, r := c.Notify.RetryGapDuration(), c.Notify.RetryCount(), c.Notify.ResumeAfterDuration(); err != nil || g != 30*time.Second || n != 0 || r != time.Minute {
		t.Errorf("30s, 0 and 1m: %v %d %v %v", g, n, r, err)
	}
	for bad, says := range map[string]string{"turn_retry_gap = \"soon\"": "notify.turn_retry_gap", "turn_retries = -1": "notify.turn_retries",
		"limit_resume_after = \"later\"": "notify.limit_resume_after"} {
		if _, err := ParseConfig("machine.toml", []byte("[notify]\n"+bad+"\n")); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it refused naming %s", bad, err, says)
		}
	}
}

// [git] status_timeout is a time, read, and a value that is not one
// is refused by name.
func TestGitStatusTimeoutIsATime(t *testing.T) {
	c, err := ParseConfig("machine.toml", []byte("[git]\nstatus_timeout = \"20s\"\n"))
	if err != nil || c.Git.Timeout() != 20*time.Second {
		t.Errorf("20s: %v %v", c.Git.Timeout(), err)
	}
	if c, err := ParseConfig("machine.toml", nil); err != nil || c.Git.Timeout() != 0 {
		t.Errorf("unset: %v %v", c.Git.Timeout(), err)
	}
	if _, err := ParseConfig("machine.toml", []byte("[git]\nstatus_timeout = \"soon\"\n")); err == nil || !strings.Contains(err.Error(), "git.status_timeout") {
		t.Errorf("soon: %v", err)
	}
}

// [git] fetch_timeout is a time, read, and a value that is not one
// is refused.
func TestFetchTimeoutIsATime(t *testing.T) {
	c, err := ParseConfig("machine.toml", []byte("[git]\nfetch_timeout = \"20s\"\n"))
	if err != nil || c.Git.FetchTimeoutDur() != 20*time.Second {
		t.Fatalf("%+v %v", c.Git, err)
	}
	if _, err := ParseConfig("machine.toml", []byte("[git]\nfetch_timeout = \"soon\"\n")); err == nil || !strings.Contains(err.Error(), "git.fetch_timeout") {
		t.Errorf("a fetch_timeout that is no time: %v", err)
	}
}

// hold_awake is off unless it says while-working, and a word it does not know
// is refused by name, never read as off.
func TestHoldAwakeIsOffOrWhileWorking(t *testing.T) {
	for body, awake := range map[string]bool{"": false, "hold_awake = \"off\"\n": false, "hold_awake = \"while-working\"\n": true} {
		c, err := ParseConfig("machine.toml", []byte(body))
		if err != nil || c.Awake() != awake {
			t.Errorf("%q: awake %v, %v", body, c.Awake(), err)
		}
	}
	if _, err := ParseConfig("machine.toml", []byte("hold_awake = \"always\"\n")); err == nil || !strings.Contains(err.Error(), "hold_awake") {
		t.Errorf("an unknown hold_awake: %v", err)
	}
}

// [clones] names a person's own clone of a repo, by owner/name, at a
// folder, absolute or from ~/; anything else is refused with its key.
func TestClonesNameAFolderPerRepo(t *testing.T) {
	docs := rooted(t, "/w/docs")
	c, err := ParseConfig("machine.toml", []byte("[clones]\n\"me/shop\" = \"~/code/shop\"\n\"me/docs\" = '"+docs+"'\n"))
	if err != nil || c.Clones["me/shop"] != "~/code/shop" || c.Clones["me/docs"] != docs {
		t.Fatalf("%+v %v", c.Clones, err)
	}
	for body, want := range map[string]string{
		"[clones]\n\"shop\" = '" + rooted(t, "/w/shop") + "'\n": `clones: "shop" is not a repo as owner/name`,
		"[clones]\n\"me/shop\" = \"code/shop\"\n":               `clones."me/shop": "code/shop" is not a folder's absolute path or one from ~/`,
		"[clones]\n\"me/../x\" = '" + rooted(t, "/w/x") + "'\n": `clones: "me/../x" is not a repo as owner/name`,
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// A table this build does not read, such as one a launcher an earlier
// build had kept here, is one warning at its line and read past:
// it blocks no start, and nothing in it turns anything on.
//
// What it costs when this fails: a machine.toml written for an earlier
// build stops every project on the machine, or an old allow_host switches
// on something its owner no longer has.
func TestATableThisBuildDoesNotReadIsWarnedAndOpensNothing(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte("cap = 4\n[runner]\nurl = \"https://box.example.com\"\nallow_host = true\n"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	var said []string
	for _, u := range c.Unknown {
		said = append(said, fmt.Sprintf("%d: %s", u.Line, u.Msg))
	}
	if want := []string{"2: runner is not a key skein knows"}; !slices.Equal(said, want) {
		t.Errorf("warnings: %q, want %q", said, want)
	}
	plain, err := ParseConfig("machine.toml", []byte("cap = 4\n"))
	if err != nil {
		t.Fatal(err)
	}
	c.Unknown = nil
	if !reflect.DeepEqual(c, plain) {
		t.Errorf("the old table changed what was read:\n%+v\nwant\n%+v", c, plain)
	}
}

// The package is two halves by file, so each can move on its own: what
// the OS says in reader.go, which forwards to internal/adapters/machine since
// that half moved there, machine.toml in file.go. A symbol in the
// wrong half is named, and machine.go, which held both, stays gone.
func TestEachSymbolIsInItsHalf(t *testing.T) {
	want := map[string]string{
		// the OS reader's names, forwarded to internal/adapters/machine
		"Info": "reader.go", "Read": "reader.go", "PressureLevel": "reader.go",
		// the trusted read of a config file, forwarded likewise
		"Untrusted": "reader.go", "ReadTrusted": "reader.go", "TooBig": "reader.go", "ConfigFiles": "reader.go",
	}
	for _, n := range []string{
		"Config", "Skein", "Git", "Notify", "Memory", "Job", "Accounts", "Home", "Guards", "View",
		"Profile", "Git.FetchTimeoutDur", "Git.Timeout", "MaxStatusTimeout", "Memory.Limits", "Memory.DeriveRule", "Memory.checkRule",
		"Disk", "DefaultDiskFloor", "Config.DiskLimits", "Disk.check", "DefaultScratchDays", "Config.ScratchAfter", "DefaultPruneEvery", "DefaultPruneFloorEvery", "Config.PruneTimes", "DefaultStoreGrowth", "Config.StoreGrowth", "Config.Watch",
		"Guards.AccountGuard", "Accounts.ApprovesMoves", "Accounts.Relinks", "Notify.check", "Notify.HeldDuration", "Notify.Durations", "Notify.QuietDuration", "DefaultQuietAfter", "Notify.ResumeAfterDuration", "DefaultLimitResumeAfter", "Notify.RetryGapDuration", "Notify.RetryCount", "DefaultTurnRetryGap", "DefaultTurnRetries",
		"Floor", "Config.WritesFloor", "Config.NotifyURL", "Config.check", "Config.checkJobs", "bashRule", "Config.JobSlots", "Config.JobCores", "Config.CoreErrors", "JobCoreReserve", "Pool", "Config.pool", "Job.Queue", "Job.Stall", "DefaultStallAfter", "Pressures",
		"PressureNormal", "size", "ConfigPath", "ReadConfig", "ParseConfig", "keyPaths", "keyPaths.keyAt", "readKeyPaths", "ParseSize",
		"MaxConfig", "ErrNoConfig", "errNoConfigDir", "workerKeys", "AwakeOff", "AwakeWorking", "Config.Awake", "Config.checkAwake",
		"Forge", "DefaultForgeShare", "DefaultForgeCache", "Config.ForgeShare", "Config.ForgeCache", "Forge.check",
		"Launcher", "LauncherSSH", "Launcher.SSH",
		"FleetRoom", "Config.checkFleets", "Config.Floors", "Config.Sharing", "Config.places", "Config.FloorsFit", "Config.floorsFit",
	} {
		want[n] = "file.go"
	}
	got := declsByFile(t, "reader.go", "file.go")
	for n, f := range want {
		if got[n] != f {
			t.Errorf("%s is in %q, and belongs in %s", n, got[n], f)
		}
	}
	for n, f := range got {
		if _, ok := want[n]; !ok {
			t.Errorf("%s in %s is in neither half's list: name its half here", n, f)
		}
	}
	if _, err := os.Stat("machine.go"); err == nil {
		t.Error("machine.go is back: its contents are reader.go and file.go")
	}
}

// declsByFile is each top-level name in files, a method as Type.Name, and the
// file it is declared in.
func declsByFile(t *testing.T, files ...string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, f := range files {
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			for _, n := range declNames(d) {
				got[n] = f
			}
		}
	}
	return got
}

func declNames(d ast.Decl) []string {
	if fn, ok := d.(*ast.FuncDecl); ok {
		if fn.Recv == nil {
			return []string{fn.Name.Name}
		}
		r := fn.Recv.List[0].Type
		if s, ok := r.(*ast.StarExpr); ok {
			r = s.X
		}
		return []string{r.(*ast.Ident).Name + "." + fn.Name.Name}
	}
	var names []string
	for _, sp := range d.(*ast.GenDecl).Specs {
		switch sp := sp.(type) {
		case *ast.TypeSpec:
			names = append(names, sp.Name.Name)
		case *ast.ValueSpec:
			for _, n := range sp.Names {
				names = append(names, n.Name)
			}
		}
	}
	return names
}

// [memory]'s per_agent, floor_fraction, floor_min and agents_per_core are
// the numbers the derived cap and floor take; a machine.toml that
// sets none, or has no [memory], leaves them at skein's defaults (0).
func TestMemoryDeriveRule(t *testing.T) {
	c, err := ParseConfig("machine.toml", []byte("[memory]\nper_agent = \"1G\"\nfloor_fraction = 0.2\nfloor_min = \"4G\"\nagents_per_core = 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := spec.DeriveRule{PerAgent: 1 << 30, FloorFraction: 0.2, FloorMin: 4 << 30, AgentsPerCore: 3}
	if got := c.Memory.DeriveRule(); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := (*Memory)(nil).DeriveRule(); got != (spec.DeriveRule{}) {
		t.Errorf("no [memory]: %+v", got)
	}
}

// [disk] available is the disk guard's floor: skein's 20G where
// machine.toml sets none, with or without a [disk] table, so a machine
// with no machine.toml is guarded too; what it sets where it does; and
// "0" turns the guard off.
func TestTheDiskFloorDefaultsTo20G(t *testing.T) {
	for body, want := range map[string]string{
		"":                               "20G default",
		"[disk]\n":                       "20G default",
		"[disk]\navailable = \"100G\"\n": "100G",
		"[disk]\navailable = \"0\"\n":    "off",
	} {
		c, err := ParseConfig("machine.toml", []byte(body))
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		got := "off"
		if l := c.DiskLimits(); l != nil {
			got = l.Available.Text
			if l.Default {
				got += " default"
			}
			if n, _ := ParseSize(l.Available.Text); !l.Available.OK || l.Available.Bytes != n {
				t.Errorf("%q: %+v", body, l.Available)
			}
		}
		if got != want {
			t.Errorf("%q: the floor is %s, want %s", body, got, want)
		}
	}
	if l := (Config{}).DiskLimits(); l == nil || l.Available.Bytes != 20<<30 {
		t.Errorf("no machine.toml: %+v", l)
	}
}

// [disk] scratch_days is how long skein prune keeps scratch untouched:
// 7 days unset, what it says where set.
func TestScratchIsKeptSevenDaysUnlessSet(t *testing.T) {
	if got := (Config{}).ScratchAfter(); got != 7*24*time.Hour {
		t.Errorf("unset: %v", got)
	}
	c, err := ParseConfig("machine.toml", []byte("[disk]\nscratch_days = 3\n"))
	if err != nil || c.ScratchAfter() != 3*24*time.Hour {
		t.Errorf("3 days: %v %v", c.ScratchAfter(), err)
	}
}

// [disk] store_growth is the growth a day past which doctor warns of a
// database: 1G unset, what it says where set, and 0 off.
func TestStoreGrowthIsAGigabyteADayUnlessSet(t *testing.T) {
	t.Parallel()
	if got := (Config{}).StoreGrowth(); got != 1<<30 {
		t.Errorf("unset: %d", got)
	}
	for text, want := range map[string]int64{"256M": 256 << 20, "0": 0} {
		c, err := ParseConfig("machine.toml", []byte("[disk]\nstore_growth = \""+text+"\"\n"))
		if err != nil || c.StoreGrowth() != want {
			t.Errorf("%s: %d %v, want %d", text, c.StoreGrowth(), err, want)
		}
	}
}

// [disk] prune_every and prune_floor_every are how often the Engine prunes,
// and how often again while the disk is below its floor: a day and an hour
// unset, what they say where set.
func TestThePruneRunsDailyAndHourlyOnTheFloorUnlessSet(t *testing.T) {
	t.Parallel()
	if every, floor := (Config{}).PruneTimes(); every != 24*time.Hour || floor != time.Hour {
		t.Errorf("unset: %v %v", every, floor)
	}
	c, err := ParseConfig("machine.toml", []byte("[disk]\nprune_every = \"6h\"\nprune_floor_every = \"10m\"\n"))
	if every, floor := c.PruneTimes(); err != nil || every != 6*time.Hour || floor != 10*time.Minute {
		t.Errorf("set: %v %v %v", every, floor, err)
	}
}

// A [pools.<name>] gives its jobs one set of slots and one queue:
// each pooled job reads the pool's slots and its name as its queue, and a
// job outside a pool keeps its own. A pool of no slots or no jobs, one
// naming a job machine.toml lacks, a job in two pools, a pooled job that
// sets its own slots, and a pool named for a job outside it are refused.
//
// What it costs when this fails: check and heavy-test each take a slot of
// their own, and two heavy runs share a box built for one, as 3 Dec's did.
func TestAPoolSharesItsSlotsAmongItsJobs(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte(`
[jobs.check]
[jobs.heavy-test]
commands = ["Bash(npm test*)"]
[jobs.build]
slots = 3
[pools.heavy]
slots = 2
jobs = ["check", "heavy-test"]
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"check", "heavy-test"} {
		if j := c.Jobs[n]; j.Pool != "heavy" || j.Slots != 2 || j.Queue(n) != "heavy" {
			t.Errorf("%s: %+v queue %s", n, j, j.Queue(n))
		}
	}
	if j := c.Jobs["build"]; j.Pool != "" || j.Slots != 3 || j.Queue("build") != "build" {
		t.Errorf("build: %+v", j)
	}
	for bad, want := range map[string]string{
		"[jobs.a]\n[pools.p]\nslots = 0\njobs = [\"a\"]\n":                                       "pools.p",
		"[jobs.a]\nslots = 1\n[pools.p]\nslots = 1\n":                                            "pools.p",
		"[jobs.a]\n[pools.p]\nslots = 1\njobs = [\"a\", \"b\"]\n":                                "b",
		"[jobs.a]\n[pools.p]\nslots = 1\njobs = [\"a\"]\n[pools.q]\nslots = 1\njobs = [\"a\"]\n": "jobs.a",
		"[jobs.a]\nslots = 1\n[pools.p]\nslots = 1\njobs = [\"a\"]\n":                            "jobs.a: slots is set",
		"[jobs.a]\n[jobs.b]\nslots = 1\n[pools.b]\nslots = 1\njobs = [\"a\"]\n":                  "pools.b",
	} {
		if _, err := ParseConfig("machine.toml", []byte(bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", bad, err, want)
		}
	}
}

// An unknown key in machine.toml is refused in the security class (locked,
// [guards], [accounts]), where a typo read as the default leaves a limit
// off, and anywhere else is a warning with its line and the key it likely
// meant, the file read past it, so one machine.toml written for a newer
// skein does not stop every project on the machine.
func TestAnUnknownKeyIsRefusedOnlyInTheSecurityClass(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"capp = 2\n":                    "1: capp is not a key skein knows. Did you mean cap?",
		"[memory]\nswap_usd = \"4G\"\n": "2: memory.swap_usd is not a key skein knows. Did you mean swap_used?",
		"[jobs.t]\nslots = 1\nslot = 1\ncommands = [\"Bash(x)\"]\n":                 "3: jobs.t.slot is not a key skein knows. Did you mean slots?",
		"[jobs.t]\nslots = 1\ncommands = [\"Bash(x*)\"]\nexcepts = [\"Bash(x)\"]\n": "4: jobs.t.excepts is not a key skein knows. Did you mean except?",
		// go-toml leaves an inline table's key out of the path it names:
		// the whole path, and its nearest.
		"[jobs]\nheavy = { slots = 1, commands = [\"Bash(x)\"], slotz = 1 }\n": "2: jobs.heavy.slotz is not a key skein knows. Did you mean slots?",
		"[disk]\nfree = \"9G\"\n":         "2: disk.free is not a key skein knows",
		"[notify]\nstal_after = \"1m\"\n": "2: notify.stal_after is not a key skein knows. Did you mean stall_after?",
		// a misspelt table: the nearest is for the table, not the key under it
		"[jbos.t]\nslots = 1\n": "1: jbos.t is not a key skein knows. Did you mean jobs?",
	} {
		c, err := ParseConfig("machine.toml", []byte(body))
		if err != nil {
			t.Errorf("%q: refused: %v", body, err)
			continue
		}
		if len(c.Unknown) != 1 || fmt.Sprintf("%d: %s", c.Unknown[0].Line, c.Unknown[0].Msg) != want {
			t.Errorf("%q: warned %+v, want %q", body, c.Unknown, want)
		}
	}
	for body, want := range map[string]string{
		"lockd = [\"cap\"]\n":                     "machine.toml:1: lockd is not a key skein knows",
		"[guards]\naccount_reserv = 90\n":         "machine.toml:2: guards.account_reserv is not a key skein knows. Did you mean account_reserve?",
		"[accounts]\nhomes = []\nthreshold = 9\n": "machine.toml:3: accounts.threshold is not a key skein knows",
		// A warned key beside a refused one: the refusal names only its own.
		"capp = 2\nlockd = [\"cap\"]\n": "machine.toml:2: lockd is not a key skein knows",
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// TestTheForgeTableReadsAndChecks: [forge]'s share and cache read, each
// unset is its default, 0 turns either off, and a share below 0, a cache
// that is no duration or a misspelt key is refused by name.
//
// What it costs when this fails: a machine's bound on an agent's calls of
// the forge is read as another number, or a typo leaves the default.
func TestTheForgeTableReadsAndChecks(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "machine.toml")
	for body, want := range map[string][2]any{
		"": {DefaultForgeShare, DefaultForgeCache},
		"[forge]\nshare = 200\ncache = \"30s\"\n": {200, 30 * time.Second},
		"[forge]\nshare = 0\ncache = \"0\"\n":     {0, time.Duration(0)},
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := ReadConfig(p)
		if err != nil || c.ForgeShare() != want[0] || c.ForgeCache() != want[1] {
			t.Errorf("%q: share %d, cache %s, %v; want %v", body, c.ForgeShare(), c.ForgeCache(), err, want)
		}
	}
	for body, want := range map[string]string{
		"[forge]\nshare = -1\n":       "forge.share is -1",
		"[forge]\ncache = \"soon\"\n": `forge.cache "soon" is not a duration`,
		"[forge]\nshares = 9\n":       "forge.shares is not a key skein knows. Did you mean share?",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadConfig(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// [floor] write is the operator's switch for the managed-file writer:
// off when missing, a bool when set, a value of
// another type refused by name, and a misspelt key read as missing, so off,
// with nearest's "Did you mean" naming write.
//
// What it costs when this fails: skein writes machine-wide policy on a
// machine whose person never turned it on, or a string "false" turns it on.
func TestFloorWriteIsOffUnlessMachineTomlSaysSo(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]bool{"cap = 4\n": false, "[floor]\nwrite = false\n": false, "[floor]\nwrite = true\n": true} {
		if c, err := ParseConfig("machine.toml", []byte(body)); err != nil || c.WritesFloor() != want {
			t.Errorf("%q: %v, %v, want %v", body, c.WritesFloor(), err, want)
		}
	}
	for _, body := range []string{"[floor]\nwrite = \"true\"\n", "[floor]\nwrite = 1\n"} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), "write") {
			t.Errorf("%q: %v, want a refusal naming write", body, err)
		}
	}
	c, err := ParseConfig("machine.toml", []byte("[floor]\nwirte = true\n"))
	said := fmt.Sprint(err, c.Unknown)
	if c.WritesFloor() || !strings.Contains(said, "Did you mean write?") {
		t.Errorf("a misspelt key: writes %v, said %s", c.WritesFloor(), said)
	}
}

// A job's cores key is read, a negative one refused, and slots x cores must
// stay under the machine's cores less JobCoreReserve: a pool's jobs share
// its slots, so the pool counts once, at its largest job's cores.
//
// What it costs when this fails: the slots can all run at once on more
// cores than the machine has, the load passes 60 on 15 cores, and the
// Engine's hooks miss their answer (a load of 60 on 15 cores).
func TestAJobsCoresAreReadAndHeldUnderTheMachinesCores(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte("[jobs.tests]\nslots = 3\ncores = 4\n[jobs.lint]\nslots = 2\ncores = 1\n"))
	if err != nil || c.Jobs["tests"].Cores != 4 {
		t.Fatalf("cores was not read: %+v %v", c.Jobs, err)
	}
	if n := c.JobCores(); n != 14 {
		t.Errorf("3 x 4 and 2 x 1 come to %d, not 14", n)
	}
	if errs := c.CoreErrors(16); len(errs) != 0 {
		t.Errorf("14 cores fit 16 less the reserve: %v", errs)
	}
	errs := c.CoreErrors(15)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "come to 14, past this machine's 15 cores less a reserve of 2 (13)") {
		t.Errorf("14 cores on 15: %v", errs)
	}
	hub, err := ParseConfig("machine.toml", []byte("[jobs.tests]\nslots = 2\ncores = 2\n[jobs.lint]\nslots = 2\ncores = 2\n[jobs.build]\nslots = 2\ncores = 2\n"))
	if err != nil || hub.JobCores() != 12 || len(hub.CoreErrors(15)) != 0 {
		t.Errorf("tests 2x2, lint 2x2, build 2x2 on 15 cores: %d, %v, %v", hub.JobCores(), hub.CoreErrors(15), err)
	}
	p, err := ParseConfig("machine.toml", []byte("[pools.p]\nslots = 2\njobs = [\"a\", \"b\"]\n[jobs.a]\ncores = 3\n[jobs.b]\ncores = 5\n"))
	if err != nil || p.JobCores() != 10 {
		t.Errorf("a pool counts once at its largest job: %d, %v", p.JobCores(), err)
	}
	if _, err := ParseConfig("machine.toml", []byte("[jobs.t]\nslots = 1\ncores = -1\n")); err == nil || !strings.Contains(err.Error(), "jobs.t: cores is -1") {
		t.Errorf("a negative cores: %v", err)
	}
}

// [disk] watch reads as the folders doctor measures; none where it is unset.
func TestDiskWatchReads(t *testing.T) {
	t.Parallel()
	a, b := rooted(t, "/var/cache/a"), rooted(t, "/var/cache/b")
	c, err := ParseConfig("machine.toml", []byte("[disk]\nwatch = ['"+a+"', '"+b+"']\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Watch(); len(got) != 2 || got[0] != a || got[1] != b {
		t.Errorf("watch %q", got)
	}
	if got := (Config{}).Watch(); got != nil {
		t.Errorf("unset watch %q", got)
	}
}

// [accounts] relink is on unless it says false.
//
// What it costs when this fails: a person who turned the relink off still
// has Remote Control typed into their sessions, or it never runs by default.
func TestRelinkIsOnUnlessSetFalse(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]bool{"": true, "[accounts]\n": true, "[accounts]\nrelink = true\n": true, "[accounts]\nrelink = false\n": false} {
		c, err := ParseConfig("machine.toml", []byte(file))
		if err != nil || c.Accounts.Relinks() != want {
			t.Errorf("%q: relinks %v, want %v (%v)", file, c.Accounts.Relinks(), want, err)
		}
	}
}

// rooted is the slash path p as this system writes an absolute one: itself
// where a path starts at /, and with the working folder's volume before it
// where a path has one. A fixture writes it into TOML between single
// quotes, which read a \ as itself.
func rooted(t *testing.T, p string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.VolumeName(wd) + filepath.FromSlash(p)
}
