package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The machine in one row names the account in use with its week's share, and how
// many there are. A usage nobody could read is unread, never 0, a machine with
// no switcher has no account row, and Claude Code is asked its version once, and
// only where there is no fleet.
//
// What it costs when this fails: the first screen shows an account with room
// that has none, or every reading of it starts claude again.
func TestTheMachineInOneRow(t *testing.T) { //nolint:paralleltest // serial: it sets the environment and swaps the runtime's version
	newProject(t, reviewerRoster)
	now := time.Now()
	sw := switcherAt(t, now, now.Add(24*time.Hour), 10)
	t.Setenv("SKEIN_CSWAP_DIR", sw)
	asked, fails := 0, errors.New("no claude")
	swap(t, &statusread.RuntimeVersion, func(context.Context) (string, error) {
		asked++
		if asked == 1 {
			return "", fails
		}
		return "2.1.340", nil
	})
	s := &appSource{d: envDirs(t)}
	got := s.computer(t.Context(), false)
	if got.Account != "acme-main at 10%" || got.Accounts != "3 accounts" || got.Claude != "" || asked != 0 {
		t.Errorf("with a fleet the machine is %+v, claude asked %d times", got, asked)
	}
	if !strings.HasSuffix(got.Disk, " GiB free") {
		t.Errorf("the disk is %q", got.Disk)
	}
	for i, want := range []string{"claude unread", "claude 2.1.340", "claude 2.1.340"} {
		if got := s.computer(t.Context(), true).Claude; got != want {
			t.Errorf("reading %d with no fleet says %q, not %q", i+1, got, want)
		}
	}
	if asked != 2 {
		t.Errorf("claude was asked its version %d times, want until it answered, twice", asked)
	}
	if err := os.Remove(filepath.Join(sw, "cache", "usage.json")); err != nil {
		t.Fatal(err)
	}
	if got := s.computer(t.Context(), false).Account; !strings.HasSuffix(got, " unread") || strings.Contains(got, "%") {
		t.Errorf("with no usage read the account is %q, not unread", got)
	}
	t.Setenv("SKEIN_CSWAP_DIR", filepath.Join(isolate.TempDir(t), "none"))
	if got := s.computer(t.Context(), false); got.Account != "" || got.Accounts != "" {
		t.Errorf("with no switcher the accounts are %q and %q", got.Account, got.Accounts)
	}
}
