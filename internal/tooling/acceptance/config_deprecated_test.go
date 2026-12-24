package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// movedKeys are the five keys that moved into [runtime.claude], each with
// its line in testdata/old-keys/skein.toml.
var movedKeys = []struct {
	key  string
	line int
}{
	{"permission_mode", 8},
	{"cross_session_inbound", 9},
	{"remote_control", 10},
	{"chrome", 11},
	{"plugins", 12},
}

// deprecatedMachine is a tidy fleet whose roster is testdata/<roster>/skein.toml,
// the fake tmux as its launcher and builder's folder a pushed clone.
func deprecatedMachine(t *testing.T, roster string) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join("testdata", roster, "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	return dir, env, run
}

// A roster that sets any of the five moved keys at the old place is refused
// at its file and line, the refusal naming the key in the runtime's block,
// and start launches nothing. The same keys in [runtime.claude] are clean,
// and config show names the block's line for each.
//
// What it costs when this fails: a roster written the old way keeps starting
// with a key skein no longer means to read, or is refused with nothing that
// says where the key goes.
func TestConfigMovedKeyIsRefused(t *testing.T) {
	t.Parallel()
	_, env, run := deprecatedMachine(t, "old-keys")
	check := run("fleet", "check")
	if check.Code == 0 {
		t.Errorf("check, old keys: exit 0:\n%s", check.Out())
	}
	for _, k := range movedKeys {
		want := fmt.Sprintf("skein.toml:%d: %s is now [runtime.claude] %s", k.line, k.key, k.key)
		if !strings.Contains(check.Out(), want) {
			t.Errorf("check, old keys: no %q:\n%s", want, check.Out())
		}
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code == 0 {
		t.Errorf("start over the old-key roster: exit 0:\n%s", r.Out())
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Errorf("a refused roster started a session:\n%s", calls(t, env))
	}

	_, _, runNew := deprecatedMachine(t, "new-keys")
	if r := runNew("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup, new keys: exit %d:\n%s", r.Code, r.Out())
	}
	if r := runNew("fleet", "check"); r.Code != 0 || strings.Contains(r.Out(), "is now [runtime.claude]") {
		t.Errorf("check, new keys: exit %d:\n%s", r.Code, r.Out())
	}
	show := runNew("agent", "show", "builder-1")
	for _, want := range []string{
		`cross_session_inbound\s+accept\s+skein\.toml:9`,
		`remote_control\s+false\s+skein\.toml:10`,
		`chrome\s+true\s+skein\.toml:11`,
		`plugins\s+plugins/review\s+skein\.toml:12`,
	} {
		if show.Code != 0 || !regexp.MustCompile(want).MatchString(show.Out()) {
			t.Errorf("config show, new keys: exit %d, no %s:\n%s", show.Code, want, show.Out())
		}
	}
}
