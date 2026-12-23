package cswap

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const fixture = "testdata/cswap"

// copyTree copies the fixture into a folder of the test's own, so a test can
// break a file without touching the one in the tree.
func copyTree(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(fixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(fixture, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// sums is every file under dir and its hash, to see that a read wrote
// nothing.
func sums(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, err := os.ReadFile(p); err == nil {
				out[p] = sha256.Sum256(b)
			}
		}
		return nil
	})
	return out
}

// Each account's 5-hour and weekly share and their resets, the active one,
// and the switch threshold, as the switcher's own files hold them. A slot
// whose usage row names another email is someone else's reading: unread,
// never shown as this account's.
//
// What it costs when this fails: the view says an account has headroom it
// doesn't, or shows another account's usage under this one's name.
func TestTheSwitchersFilesGiveEachAccountsUsage(t *testing.T) {
	dir := copyTree(t)
	before := sums(t, dir)
	r, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Accounts) != 3 || r.Active != 2 || len(r.Unread) != 0 {
		t.Fatalf("%+v", r)
	}
	alex, work, kim := r.Accounts[0], r.Accounts[1], r.Accounts[2]
	if alex.Name != "alex@example.com" || work.Name != "work" || !work.Active || alex.Active {
		t.Errorf("names and the active one: %+v %+v", alex, work)
	}
	if alex.SessionPct == nil || *alex.SessionPct != 12 || *alex.WeekPct != 48 ||
		!alex.SessionReset.Equal(time.Date(2026, 10, 21, 15, 0, 0, 123456000, time.UTC)) ||
		!alex.WeekReset.Equal(time.Date(2026, 10, 24, 8, 0, 0, 0, time.UTC)) ||
		!alex.ReadAt.Equal(time.Date(2026, 10, 21, 9, 0, 0, 500000000, time.UTC)) || alex.Why != "" {
		t.Errorf("alex: %+v", alex)
	}
	if kim.SessionPct != nil || kim.WeekPct != nil || !strings.Contains(kim.Why, "another account") {
		t.Errorf("a reused slot was read as this account's: %+v", kim)
	}
	if r.SwitchPct == nil || *r.SwitchPct != 85 {
		t.Errorf("threshold %v", r.SwitchPct)
	}
	if after := sums(t, dir); len(after) != len(before) {
		t.Errorf("the read left %d files where there were %d", len(after), len(before))
	} else {
		for p, h := range before {
			if after[p] != h {
				t.Errorf("the read changed %s", p)
			}
		}
	}
}

// The credential files beside the usage are never opened: a folder of them
// the reader cannot enter changes nothing.
func TestTheReaderNeverOpensACredential(t *testing.T) {
	dir := copyTree(t)
	creds := filepath.Join(dir, "credentials")
	if err := os.Chmod(creds, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(creds, 0o700) })
	if _, err := os.ReadDir(creds); err == nil {
		t.Skip("needs a folder the user cannot enter, and this account enters it") //nolint:forbidigo // tests.admission.5: root, or a system whose mode bits do not close a folder, enters it, so the read proves nothing
	}
	r, err := Read(dir)
	if err != nil || len(r.Accounts) != 3 || len(r.Unread) != 0 {
		t.Errorf("%+v %v", r, err)
	}
}

// What can't be read is unread, file by file: no folder, a broken usage
// table, a schema this reader doesn't know, broken settings. The default
// threshold is cswap's own where settings.json says none.
func TestWhatTheSwitcherDoesNotSayIsUnread(t *testing.T) {
	if _, err := Read(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrNoSwitcher) {
		t.Errorf("no folder: %v", err)
	}
	dir := copyTree(t)
	_ = os.Remove(filepath.Join(dir, "settings.json"))
	_ = os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(`{"schemaVersion": 3, "accounts": {}}`), 0o600)
	r, err := Read(dir)
	if err != nil || r.SwitchPct == nil || *r.SwitchPct != 90 || len(r.Unread) != 1 || !strings.Contains(r.Unread[0], "schema 3") {
		t.Fatalf("%+v %v", r, err)
	}
	for _, a := range r.Accounts {
		if a.SessionPct != nil || a.WeekPct != nil || a.Why == "" {
			t.Errorf("%s was read from a table of a schema not known: %+v", a.Name, a)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(`{"schemaVersion": 2, "accounts": {"1": {"email": "alex@example.com", "lastError": "429"}}}`), 0o600)
	r, _ = Read(dir)
	if r.SwitchPct != nil || len(r.Unread) != 1 || !strings.Contains(r.Accounts[0].Why, "429") || !strings.Contains(r.Accounts[1].Why, "has not read") {
		t.Errorf("%+v", r)
	}
	_ = os.WriteFile(filepath.Join(dir, "sequence.json"), []byte(`[`), 0o600)
	if r, err = Read(dir); err != nil || len(r.Accounts) != 0 || len(r.Unread) != 1 {
		t.Errorf("a broken sequence: %+v %v", r, err)
	}
}

// A session in the default config home runs on the active account, one in
// a cswap run profile on the account its folder names, and anything else is
// unread.
func TestASessionsAccountComesFromItsFolder(t *testing.T) {
	r := Report{Dir: "/data/cswap", Active: 2}
	for _, c := range []struct {
		sessions string
		want     int
	}{
		{"/home/someone/.claude/sessions", 2},
		{"/data/cswap/sessions/3-kim-example-com/sessions", 3},
		{"/data/cswap/sessions/x-kim/sessions", 0},
		{"/data/cswap/sessions/3-kim/other", 0},
		{"/home/someone/.claude-work/sessions", 0},
	} {
		if got := r.For(c.sessions, "/home/someone/.claude"); got != c.want {
			t.Errorf("%s: %d, want %d", c.sessions, got, c.want)
		}
	}
	if a, ok := (Report{Accounts: []Account{{Number: 3, Name: "kim"}}}).Named(3); !ok || a.Name != "kim" {
		t.Error("named")
	}
}

func TestTheFolderIsCswapsOwnUnlessToldOtherwise(t *testing.T) {
	t.Setenv("SKEIN_CSWAP_DIR", "/x/cswap")
	if d, _ := Dir(environ.Env{}); d != "/x/cswap" {
		t.Error(d)
	}
	t.Setenv("SKEIN_CSWAP_DIR", "")
	home, data := isolate.TempDir(t), isolate.TempDir(t)
	t.Setenv(appdirs.HomeVar, home)
	want := filepath.Join(home, ".claude-swap-backup")
	if own, err := appdirs.Sources(appdirs.Native); err == nil && own.Data != own.State {
		t.Setenv(own.Data, data)
		want = filepath.Join(data, "claude-swap")
	}
	if d, _ := Dir(environ.Env{}); d != want {
		t.Errorf("%s, want %s", d, want)
	}
}

// A plan with no five-hour window: cswap writes a good reading with seven_day
// and a scoped list and no five_hour key. That is read, with no session
// share (nil, never 0) and NoSession said; a reading with neither window, or
// with the five-hour one alone, is still unread (R5).
//
// What it costs when this fails: every start on such an account queues for
// good, since the account guard refuses a reading that holds one window.
func TestAnAccountWithNoFiveHourWindowIsReadWithoutOne(t *testing.T) {
	dir := copyTree(t)
	usage := `{"schemaVersion": 2, "accounts": {
	  "1": {"email": "alex@example.com", "fetchedAt": 1792573200.5, "lastError": null,
	        "lastGood": {"seven_day": {"pct": 0.0, "resets_at": "2026-10-24T08:00:00+00:00", "clock": "08:00", "countdown": "3d"},
	                     "scoped": [{"name": "model-a", "pct": 4.0, "resets_at": "2026-10-24T08:00:00+00:00"}]}},
	  "2": {"email": "sam@example.com", "fetchedAt": 1792573200.5, "lastGood": {"scoped": []}},
	  "3": {"email": "kim@example.com", "fetchedAt": 1792573200.5, "lastGood": {"five_hour": {"pct": 5.0}}}}}`
	_ = os.WriteFile(filepath.Join(dir, "cache", "usage.json"), []byte(usage), 0o600)
	r, err := Read(dir)
	if err != nil || len(r.Accounts) != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	a := r.Accounts[0]
	if a.Why != "" || !a.NoSession || a.SessionPct != nil || a.WeekPct == nil || *a.WeekPct != 0 || a.WeekReset == nil {
		t.Errorf("seven_day only: %+v", a)
	}
	if b := r.Accounts[1]; b.Why != "the reading holds no window" || b.NoSession {
		t.Errorf("neither window: %+v", b)
	}
	if c := r.Accounts[2]; c.Why == "" || c.NoSession {
		t.Errorf("five_hour only: %+v", c)
	}
}

func TestTheSourcesAreRegistered(t *testing.T) {
	reg := Sources(copyTree(t))
	src, ok := reg.Get("cswap")
	if !ok || src.Name() != "cswap" {
		t.Fatal(reg.Names())
	}
	if r, err := src.Read(context.Background()); err != nil || len(r.Accounts) != 3 {
		t.Errorf("%v %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.Read(ctx); err == nil {
		t.Error("a cancelled read read")
	}
	f := &Fake{Err: errors.New("x")}
	if _, err := f.Read(context.Background()); err == nil || f.Calls != 1 || f.Name() != "fake" {
		t.Error(f)
	}
}
