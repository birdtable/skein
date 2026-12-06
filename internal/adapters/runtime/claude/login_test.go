package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A home is signed in where its .claude.json
// names an account or a key, and not where it names none or has none yet;
// one that can't be parsed is unread. Only presence is read: the account's
// fields never reach the reading, and a home is named by its label,
// never its folder.
//
// What it costs when this fails: a home with no sign-in reads as one, and
// every start there waits at Claude's login, or an account's address
// reaches a finding.
func TestALoginIsReadByPresenceAlone(t *testing.T) {
	dir := t.TempDir()
	h := Home{Label: "work", Dir: dir}
	if a := Login(h); a.Got != spec.No || !strings.Contains(a.Detail, "no .claude.json yet") || a.Of != "home work" || strings.Contains(a.Where+a.Detail+a.Of, dir) {
		t.Errorf("no file: %+v", a)
	}
	for body, want := range map[string]spec.Tri{
		`{"oauthAccount": {"emailAddress": "ops@example.com"}}`: spec.Yes,
		`{"primaryApiKey": "a-key-value"}`:                      spec.Yes,
		`{"oauthAccount": null, "projects": {}}`:                spec.No,
		`{"oauthAccount": {}}`:                                  spec.No,
		`{}`:                                                    spec.No,
		`not json`:                                              spec.Unread,
	} {
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		a := Login(h)
		if a.Got != want || strings.Contains(a.Detail+a.Where, "example.com") || strings.Contains(a.Detail+a.Where, "a-key-value") {
			t.Errorf("%s: %+v, want %v", body, a, want)
		}
	}
}

// ParseLogin reads a file Claude writes, so it takes any bytes without
// panicking, and says Yes only for an object.
func FuzzParseLogin(f *testing.F) {
	for _, s := range []string{`{"oauthAccount": {"a": 1}}`, `{"primaryApiKey": "k"}`, `{}`, `[]`, `null`, ``} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if got, why := ParseLogin(b); got == spec.Yes && why != "" {
			t.Errorf("yes with a reason: %q", why)
		}
	})
}
