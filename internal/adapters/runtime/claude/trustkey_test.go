package claude

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A folder's key in Claude's projects is its path with the system's
// separator written /, whatever that separator is, and a path already so
// written is left as it is.
//
// What it costs when this fails: on a system whose separator is \ skein
// trusts a key Claude never reads, and every start sits at the trust dialog
// until a person answers it.
func TestAFoldersKeyIsWrittenAsClaudeWritesIt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		dir  string
		sep  rune
		want string
	}{
		{`C:\Users\someone\acme\agents\hub`, '\\', "C:/Users/someone/acme/agents/hub"},
		{`C:\`, '\\', "C:/"},
		{`C:/Users/someone/acme`, '\\', "C:/Users/someone/acme"},
		{"/someone/acme/agents/hub", '/', "/someone/acme/agents/hub"},
		{`/someone/ac\me`, '/', `/someone/ac\me`},
	}
	if len(cases) == 0 {
		t.Fatal("no case was read")
	}
	for _, tc := range cases {
		if got := projectKey(tc.dir, tc.sep); got != tc.want {
			t.Errorf("projectKey(%q, %q) = %q, want %q", tc.dir, tc.sep, got, tc.want)
		}
	}
}

// What skein writes for a folder is the one key ProjectKey names, and what
// it reads back is that key: a file holding only the folder's path as the
// system spells it, where that is another spelling, is not trusted, and a
// folder above, keyed as Claude keys it, lends its trust.
//
// What it costs when this fails: the write and the read disagree, so a
// trusted folder is written again at every start, or an untrusted one is
// read as trusted and the dialog waits unseen.
func TestTrustIsWrittenAndReadByClaudesKey(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join(string(filepath.Separator), "someone", "acme", "agents", "hub"))
	if err != nil {
		t.Fatal(err)
	}
	out, changed, err := withTrust([]byte(`{"projects":{}}`), root)
	if err != nil || !changed {
		t.Fatalf("withTrust: changed %v, %v", changed, err)
	}
	var g struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if err := json.Unmarshal(out, &g); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Projects[ProjectKey(root)]; !ok || len(g.Projects) != 1 {
		t.Errorf("the keys written are %v, want %q alone", g.Projects, ProjectKey(root))
	}
	if v, err := ParseTrusted(out, root, root); v != spec.Yes || err != nil {
		t.Errorf("the folder just trusted reads %v, %v", v, err)
	}
	if _, again, err := withTrust(out, root); again || err != nil {
		t.Errorf("a second write changed the file: %v, %v", again, err)
	}
	above, err := json.Marshal(map[string]any{"projects": map[string]any{ProjectKey(filepath.Dir(root)): map[string]bool{"hasTrustDialogAccepted": true}}})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := ParseTrusted(above, root, ""); v != spec.Yes || err != nil {
		t.Errorf("a folder under a trusted one reads %v, %v", v, err)
	}
	if v, err := ParseTrusted(above, root, root); v != spec.No || err != nil {
		t.Errorf("a folder read by its own key alone reads %v, %v, want no", v, err)
	}
	if native := root; native != ProjectKey(root) {
		other, err := json.Marshal(map[string]any{"projects": map[string]any{native: map[string]bool{"hasTrustDialogAccepted": true}}})
		if err != nil {
			t.Fatal(err)
		}
		if v, err := ParseTrusted(other, root, root); v != spec.No || err != nil {
			t.Errorf("a key in a spelling Claude does not write reads %v, %v, want no", v, err)
		}
	}
}
