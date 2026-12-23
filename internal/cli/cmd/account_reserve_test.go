package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// switcherAt writes a cswap folder of three made-up accounts, all at week
// percent of their 7-day window, read a minute ago, the 7-day window
// resetting at week; it returns the folder.
func switcherAt(t *testing.T, now, week time.Time, pct int) string {
	t.Helper()
	sw := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sw, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	five := now.Add(5 * time.Hour).UTC()
	acct := func(n int, name string) string {
		return fmt.Sprintf(`"%d": {"email": "u%d@example.com", "alias": "acme-%s", "organizationUuid": "org-%d"}`, n, n, name, n)
	}
	use := func(n int) string {
		return fmt.Sprintf(`"%d": {"email": "u%d@example.com", "organizationUuid": "org-%d", "lastGood": {"five_hour": {"pct": 20, "resets_at": %q}, "seven_day": {"pct": %d, "resets_at": %q}}, "fetchedAt": %d}`,
			n, n, n, five.Format(time.RFC3339), pct, week.UTC().Format(time.RFC3339), now.Unix()-60)
	}
	seq := `{"activeAccountNumber": 1, "sequence": [1, 2, 3], "accounts": {` + acct(1, "main") + "," + acct(2, "two") + "," + acct(3, "three") + `}}`
	usage := `{"schemaVersion": 2, "accounts": {` + use(1) + "," + use(2) + "," + use(3) + `}}`
	for name, body := range map[string]string{"sequence.json": seq, "cache/usage.json": usage} {
		if err := os.WriteFile(filepath.Join(sw, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return sw
}

const reviewerRoster = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[[agent]]\nname = \"reviewer\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"reviewer\"\n"

// machineToml writes the test's machine.toml.
func machineToml(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(envDirs(t).Config)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machine.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// #555: a start held by an account's limit says which window resets and on
// what date, and carries no "nobody is idle past its park_after yet" line:
// parking frees no account, so the line pointed at nothing.
//
// What it costs when this fails: a hub told "until 13:59Z" for a reset five
// days away, and "nobody is idle" for a hold no parking could lift.
func TestAStartHeldByALimitNamesTheDateAndHasNoRoomLine(t *testing.T) {
	now := time.Now()
	week := now.Add(5*24*time.Hour + 3*time.Hour).UTC()
	sw := switcherAt(t, now, week, 99)
	p := newProject(t, reviewerRoster)
	t.Setenv("SKEIN_CSWAP_DIR", sw)
	p.worktree(t, "reviewer")
	dryRun(t, true)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "reviewer"}) })
	out = idleSettled(out)
	wantWhen := week.UTC().Format("Mon 2 Jan 15:04") + "Z"
	if code != 0 || !strings.Contains(out, "reviewer   would be queued: limit, until "+wantWhen+" (7-day window resets)") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if strings.Contains(out, "make room now") || strings.Contains(out, "when room frees") {
		t.Errorf("a limit's hold has a room line:\n%s", out)
	}
}

// R4: a start held because a check could not be read ends failed, naming
// what was not read, and not 0 as a start waiting for room does.
//
// What it costs when this fails: a script reads exit 0 and takes a switcher
// that lost its usage table for a start that only waits its turn.
func TestAStartHeldByAnUnreadCheckFails(t *testing.T) {
	now := time.Now()
	sw := switcherAt(t, now, now.Add(24*time.Hour), 20)
	if err := os.Remove(filepath.Join(sw, "cache", "usage.json")); err != nil {
		t.Fatal(err)
	}
	p := newProject(t, reviewerRoster)
	t.Setenv("SKEIN_CSWAP_DIR", sw)
	p.worktree(t, "reviewer")
	dryRun(t, false)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "reviewer"}) })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "cache/usage.json") {
		t.Fatalf("start with no usage table: exit %d\n%s", code, out)
	}
}

// #555: machine.toml's account_reserve reaches the guard of skein agent start and
// of doctor. Three accounts at 96% are held under the default of 95, and
// start under a reserve of 99.
//
// What it costs when this fails: the key reads, validates and does nothing,
// and a start is held at 95 whatever machine.toml says.
func TestTheReserveInMachineTomlReachesStartAndDoctor(t *testing.T) {
	now := time.Now()
	sw := switcherAt(t, now, now.Add(3*24*time.Hour), 96)
	p := newProject(t, reviewerRoster)
	t.Setenv("SKEIN_CSWAP_DIR", sw)
	p.worktree(t, "reviewer")
	dryRun(t, true)
	start := func() (string, int) {
		out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "reviewer"}) })
		return out, code
	}
	doctor := func() string {
		return ReadDoctor(t.Context(), time.Now, p.file).Guard.Verdict
	}
	out, code := start()
	if code != 0 || !strings.Contains(out, "every account is at or above account_reserve, 95%") {
		t.Fatalf("the default reserve: exit %d\n%s", code, out)
	}
	if v := doctor(); !strings.Contains(v, "a start now would be refused") || !strings.Contains(v, "account_reserve, 95%") {
		t.Errorf("doctor, the default reserve: %q", v)
	}
	machineToml(t, "[guards]\naccount_reserve = 99\n")
	out, code = start()
	if code != 0 || !strings.Contains(out, "would start      reviewer") {
		t.Fatalf("a reserve of 99: exit %d\n%s", code, out)
	}
	if v := doctor(); strings.Contains(v, "refused") {
		t.Errorf("doctor, a reserve of 99: %q", v)
	}
}
