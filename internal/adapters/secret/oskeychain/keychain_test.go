package oskeychain

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-proc/proc"
	"github.com/zalando/go-keyring"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// exercise is the contract every Store keeps: a Set then a Get round-trips,
// a later Set replaces, a missing name is ErrNotFound for Get and Delete,
// and a Delete takes the secret away.
func exercise(t *testing.T, s Store) {
	t.Helper()
	if _, err := s.Get("acme", "token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get of a missing name = %v, want ErrNotFound", err)
	}
	if err := s.Set("acme", "token", "one"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("acme", "token", "two"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get("acme", "token"); err != nil || got != "two" {
		t.Fatalf("Get after Set = %q, %v, want two", got, err)
	}
	if _, err := s.Get("other", "token"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another service's Get = %v, want ErrNotFound", err)
	}
	if err := s.Delete("acme", "token"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("acme", "token"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete of a deleted name = %v, want ErrNotFound", err)
	}
}

// Set then Get round-trips on the in-memory fake, and a missing name is
// not found.
//
// What it costs when this fails: a caller that holds a token (the identity
// token, the approval key) is handed a wrong or empty one, or cannot tell
// "never stored" from "store broken" and writes the token somewhere else.
func TestFake(t *testing.T) {
	t.Parallel()
	exercise(t, &Fake{})
}

// The Keychain keeps the same contract over go-keyring's in-memory provider,
// which a test swaps in so the machine's real keychain is never touched.
//
// What it costs when this fails: the adapter maps the library's answers
// wrongly, and the real keychain's missing name reads as a broken store.
func TestKeychainOverTheLibrarysMock(t *testing.T) { //nolint:paralleltest // swaps go-keyring's one global provider
	keyring.MockInit()
	exercise(t, Keychain{})
}

// A platform with no keychain answers ErrUnavailable and writes no file:
// not in the working folder, the home or the temp folder (R6).
//
// What it costs when this fails: a secret lands in a plain file under the
// person's home, which skein promised never to hold.
func TestUnavailableWritesNoFile(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service on this machine"))
	dir := isolate.TempDir(t)
	t.Chdir(dir)
	isolate.Home(t, dir)
	at, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{at.Config, at.State, at.Cache, at.Run, at.Data} {
		t.Setenv(v, dir)
	}
	temp, err := proc.TempEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range temp {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	k := Keychain{}
	const secret = "tok-example"
	for name, err := range map[string]error{
		"set":    k.Set("acme", "token", secret),
		"delete": k.Delete("acme", "token"),
		"get":    func() error { _, err := k.Get("acme", "token"); return err }(),
	} {
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s = %v, want ErrUnavailable", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "no secret service")) {
			t.Errorf("%s's error %q carries the value or the library's text", name, err)
		}
	}
	var left []string
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != dir {
			left = append(left, p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("an unavailable keychain left files behind: %q", left)
	}
}
