package roster

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestSizesReadAsPeopleWriteThem(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte(`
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
	if (MachineGuards{}).AccountGuard() != true {
		t.Error("an unset guard is off")
	}
	for _, bad := range []string{`[accounts]` + "\n" + `homes = [{ label = "w" }]`, `[accounts]` + "\n" + `homes = [{ label = "w", dir = "/a" }, { label = "w", dir = "/b" }]`, "[guards]\nmemory = true"} {
		if _, err := parseMachine("machine.toml", []byte(bad)); err == nil {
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
	c, err := parseMachine("machine.toml", []byte(`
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
	if c, err := parseMachine("machine.toml", []byte("[accounts]\nhomes = [{ label = \"w\", dir = \"/x\" }]\n")); err != nil || c.Accounts.Scoped != nil {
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
		_, err := parseMachine("machine.toml", []byte(file))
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
		c, err := parseMachine("machine.toml", []byte(file))
		if err != nil || c.Accounts.ApprovesMoves() != want {
			t.Errorf("%q: approves %v, want %v (%v)", file, c.Accounts.ApprovesMoves(), want, err)
		}
	}
	if _, err := parseMachine("machine.toml", []byte("[accounts]\napprove_moves = \"yes\"\n")); err == nil {
		t.Error(`approve_moves = "yes" was read`)
	}
}

// [memory], [jobs] and [defaults] read, and a broken threshold or slot is
// refused with its key: a misspelt guard must never be off.
func TestTheGuardsTablesReadAndCheck(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	p := filepath.Join(dir, "machine.toml")
	ok := "[memory]\navailable = \"6G\"\npressure = \"warn\"\n[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test*)\"]\n[defaults]\ncontext_max = 400_000\n[guards]\naccount_reserve = 70\n"
	if err := os.WriteFile(p, []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := readMachine(p)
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
	if c, err := readMachine(p); err != nil || c.Jobs["check"].Slots != 2 || len(c.Jobs["check"].Commands) != 0 {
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
		if _, err := readMachine(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// [notify] takes a topic URL the person runs and two times, and refuses
// ntfy.sh's public server, a login in the URL, and a time that is no time
// (the design of unattended runs).
func TestNotifyIsChecked(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[notify]\nntfy = \"https://box.example.com/skein\"\nstall_after = \"20m\"\n"))
	if err != nil || c.Notify.Ntfy == "" {
		t.Fatal(err)
	}
	if s, w := c.Notify.Durations(); s.Minutes() != 20 || w.Minutes() != 10 {
		t.Errorf("%v %v", s, w)
	}
	if c.Notify.HeldDuration().Minutes() != 5 {
		t.Error("held_after defaults to 5m")
	}
	if h, err := parseMachine("machine.toml", []byte("[notify]\nheld_after = \"2m\"\n")); err != nil || h.Notify.HeldDuration().Minutes() != 2 {
		t.Errorf("held_after: %v", err)
	}
	if _, err := parseMachine("machine.toml", []byte("[notify]\nheld_after = \"soon\"\n")); err == nil {
		t.Error("held_after that is no time")
	}
	if c.Notify.QuietDuration() != 30*time.Minute {
		t.Error("quiet_after defaults to 30m")
	}
	if q, err := parseMachine("machine.toml", []byte("[notify]\nquiet_after = \"45m\"\n")); err != nil || q.Notify.QuietDuration() != 45*time.Minute {
		t.Errorf("quiet_after: %v", err)
	}
	if _, err := parseMachine("machine.toml", []byte("[notify]\nquiet_after = \"soon\"\n")); err == nil {
		t.Error("quiet_after that is no time")
	}
	var none *MachineNotify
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
		if _, err := parseMachine("machine.toml", []byte("[notify]\n"+bad+"\n")); err == nil {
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
	var none *MachineNotify
	if g, n, r := none.RetryGapDuration(), none.RetryCount(), none.ResumeAfterDuration(); g != 2*time.Minute || n != 3 || r != 5*time.Minute {
		t.Errorf("the defaults: %v %d %v", g, n, r)
	}
	c, err := parseMachine("machine.toml", []byte("[notify]\nturn_retry_gap = \"30s\"\nturn_retries = 0\nlimit_resume_after = \"1m\"\n"))
	if g, n, r := c.Notify.RetryGapDuration(), c.Notify.RetryCount(), c.Notify.ResumeAfterDuration(); err != nil || g != 30*time.Second || n != 0 || r != time.Minute {
		t.Errorf("30s, 0 and 1m: %v %d %v %v", g, n, r, err)
	}
	for bad, says := range map[string]string{"turn_retry_gap = \"soon\"": "notify.turn_retry_gap", "turn_retries = -1": "notify.turn_retries",
		"limit_resume_after = \"later\"": "notify.limit_resume_after"} {
		if _, err := parseMachine("machine.toml", []byte("[notify]\n"+bad+"\n")); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it refused naming %s", bad, err, says)
		}
	}
}

// [git] status_timeout is a time, read, and a value that is not one
// is refused by name.
func TestGitStatusTimeoutIsATime(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[git]\nstatus_timeout = \"20s\"\n"))
	if err != nil || c.Git.Timeout() != 20*time.Second {
		t.Errorf("20s: %v %v", c.Git.Timeout(), err)
	}
	if c, err := parseMachine("machine.toml", nil); err != nil || c.Git.Timeout() != 0 {
		t.Errorf("unset: %v %v", c.Git.Timeout(), err)
	}
	if _, err := parseMachine("machine.toml", []byte("[git]\nstatus_timeout = \"soon\"\n")); err == nil || !strings.Contains(err.Error(), "git.status_timeout") {
		t.Errorf("soon: %v", err)
	}
}

// [git] fetch_timeout is a time, read, and a value that is not one
// is refused.
func TestFetchTimeoutIsATime(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[git]\nfetch_timeout = \"20s\"\n"))
	if err != nil || c.Git.FetchTimeoutDur() != 20*time.Second {
		t.Fatalf("%+v %v", c.Git, err)
	}
	if _, err := parseMachine("machine.toml", []byte("[git]\nfetch_timeout = \"soon\"\n")); err == nil || !strings.Contains(err.Error(), "git.fetch_timeout") {
		t.Errorf("a fetch_timeout that is no time: %v", err)
	}
}

// hold_awake is off unless it says while-working, and a word it does not know
// is refused by name, never read as off.
func TestHoldAwakeIsOffOrWhileWorking(t *testing.T) {
	t.Parallel()
	for body, awake := range map[string]bool{"": false, "hold_awake = \"off\"\n": false, "hold_awake = \"while-working\"\n": true} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil || c.Awake() != awake {
			t.Errorf("%q: awake %v, %v", body, c.Awake(), err)
		}
	}
	if _, err := parseMachine("machine.toml", []byte("hold_awake = \"always\"\n")); err == nil || !strings.Contains(err.Error(), "hold_awake") {
		t.Errorf("an unknown hold_awake: %v", err)
	}
}

// [clones] names a person's own clone of a repo, by owner/name, at a
// folder, absolute or from ~/; anything else is refused with its key.
func TestClonesNameAFolderPerRepo(t *testing.T) {
	t.Parallel()
	docs := rooted(t, "/w/docs")
	c, err := parseMachine("machine.toml", []byte("[clones]\n\"me/shop\" = \"~/code/shop\"\n\"me/docs\" = '"+docs+"'\n"))
	if err != nil || c.Clones["me/shop"] != "~/code/shop" || c.Clones["me/docs"] != docs {
		t.Fatalf("%+v %v", c.Clones, err)
	}
	for body, want := range map[string]string{
		"[clones]\n\"shop\" = '" + rooted(t, "/w/shop") + "'\n": `clones: "shop" is not a repo as owner/name`,
		"[clones]\n\"me/shop\" = \"code/shop\"\n":               `clones."me/shop": "code/shop" is not a folder's absolute path or one from ~/`,
		"[clones]\n\"me/../x\" = '" + rooted(t, "/w/x") + "'\n": `clones: "me/../x" is not a repo as owner/name`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// [memory]'s per_agent, floor_fraction, floor_min and agents_per_core are
// the numbers the derived cap and floor take; a machine.toml that
// sets none, or has no [memory], leaves them at skein's defaults (0).
func TestMemoryDeriveRule(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[memory]\nper_agent = \"1G\"\nfloor_fraction = 0.2\nfloor_min = \"4G\"\nagents_per_core = 3\n"))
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
	t.Parallel()
	for body, want := range map[string]string{
		"":                               "20G default",
		"[disk]\n":                       "20G default",
		"[disk]\navailable = \"100G\"\n": "100G",
		"[disk]\navailable = \"0\"\n":    "off",
	} {
		c, err := parseMachine("machine.toml", []byte(body))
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
	if l := (Machine{}).DiskLimits(); l == nil || l.Available.Bytes != 20<<30 {
		t.Errorf("no machine.toml: %+v", l)
	}
}

// [disk] scratch_days is how long skein prune keeps scratch untouched:
// 7 days unset, what it says where set.
func TestScratchIsKeptSevenDaysUnlessSet(t *testing.T) {
	t.Parallel()
	if got := (Machine{}).ScratchAfter(); got != 7*24*time.Hour {
		t.Errorf("unset: %v", got)
	}
	c, err := parseMachine("machine.toml", []byte("[disk]\nscratch_days = 3\n"))
	if err != nil || c.ScratchAfter() != 3*24*time.Hour {
		t.Errorf("3 days: %v %v", c.ScratchAfter(), err)
	}
}

// [disk] store_growth is the growth a day past which doctor warns of a
// database: 1G unset, what it says where set, and 0 off.
func TestStoreGrowthIsAGigabyteADayUnlessSet(t *testing.T) {
	t.Parallel()
	if got := (Machine{}).StoreGrowth(); got != 1<<30 {
		t.Errorf("unset: %d", got)
	}
	for text, want := range map[string]int64{"256M": 256 << 20, "0": 0} {
		c, err := parseMachine("machine.toml", []byte("[disk]\nstore_growth = \""+text+"\"\n"))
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
	if every, floor := (Machine{}).PruneTimes(); every != 24*time.Hour || floor != time.Hour {
		t.Errorf("unset: %v %v", every, floor)
	}
	c, err := parseMachine("machine.toml", []byte("[disk]\nprune_every = \"6h\"\nprune_floor_every = \"10m\"\n"))
	if every, floor := c.PruneTimes(); err != nil || every != 6*time.Hour || floor != 10*time.Minute {
		t.Errorf("set: %v %v %v", every, floor, err)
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
	p := filepath.Join(isolate.TempDir(t), "machine.toml")
	for body, want := range map[string][2]any{
		"": {DefaultForgeShare, DefaultForgeCache},
		"[forge]\nshare = 200\ncache = \"30s\"\n": {200, 30 * time.Second},
		"[forge]\nshare = 0\ncache = \"0\"\n":     {0, time.Duration(0)},
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := readMachine(p)
		if err != nil || c.ForgeShare() != want[0] || c.ForgeCache() != want[1] {
			t.Errorf("%q: share %d, cache %s, %v; want %v", body, c.ForgeShare(), c.ForgeCache(), err, want)
		}
	}
	for body, want := range map[string]string{
		"[forge]\nshare = -1\n":       "forge.share is -1",
		"[forge]\ncache = \"soon\"\n": `forge.cache "soon" is not a duration`,
		"[forge]\nshares = 9\n":       "forge.shares is not a key skein knows (expected a key of [forge]). Did you mean share?",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readMachine(p); err == nil || !strings.Contains(err.Error(), want) {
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
		if c, err := parseMachine("machine.toml", []byte(body)); err != nil || c.WritesFloor() != want {
			t.Errorf("%q: %v, %v, want %v", body, c.WritesFloor(), err, want)
		}
	}
	for _, body := range []string{"[floor]\nwrite = \"true\"\n", "[floor]\nwrite = 1\n"} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), "write") {
			t.Errorf("%q: %v, want a refusal naming write", body, err)
		}
	}
	c, err := parseMachine("machine.toml", []byte("[floor]\nwirte = true\n"))
	said := fmt.Sprint(err, c.Unknown)
	if c.WritesFloor() || !strings.Contains(said, "Did you mean write?") {
		t.Errorf("a misspelt key: writes %v, said %s", c.WritesFloor(), said)
	}
}

// [disk] watch reads as the folders doctor measures; none where it is unset.
func TestDiskWatchReads(t *testing.T) {
	t.Parallel()
	a, b := rooted(t, "/var/cache/a"), rooted(t, "/var/cache/b")
	c, err := parseMachine("machine.toml", []byte("[disk]\nwatch = ['"+a+"', '"+b+"']\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Watch(); len(got) != 2 || got[0] != a || got[1] != b {
		t.Errorf("watch %q", got)
	}
	if got := (Machine{}).Watch(); got != nil {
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
		c, err := parseMachine("machine.toml", []byte(file))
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
