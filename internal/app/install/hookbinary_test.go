package install

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/confine"
)

// dirWriter is the edge a caller hands Hook, over a real folder, counting
// its writes.
type dirWriter struct {
	dir    string
	writes int
}

func (w *dirWriter) Write(name string, b []byte, perm fs.FileMode) error {
	w.writes++
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return err
	}
	p := filepath.Join(w.dir, name)
	if err := os.WriteFile(p, b, perm); err != nil {
		return err
	}
	return os.Chmod(p, perm)
}

// Setup writes the hook binary and its digest once, a
// rerun with the same binary writes nothing, and a changed binary updates
// both. The digest is the sha256 of the installed copy's bytes.
//
// What it costs when this fails: the version pins a digest that is not the
// binary's, so every hook event is refused as a mismatch, or a changed
// binary runs under the old digest.
func TestHookInstall(t *testing.T) {
	t.Parallel()
	srcDir, bin := t.TempDir(), filepath.Join(t.TempDir(), "bin")
	w := &dirWriter{dir: bin}

	install := func(content string) bool {
		t.Helper()
		if err := os.WriteFile(filepath.Join(srcDir, "skein-hook"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, err := Hook(os.DirFS(srcDir), "skein-hook", os.DirFS(bin), w)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	check := func(content string) {
		t.Helper()
		copied, err := os.ReadFile(filepath.Join(bin, HookName))
		if err != nil || string(copied) != content {
			t.Fatalf("the installed copy holds %q (%v), want %q", copied, err, content)
		}
		sum := sha256.Sum256(copied)
		got, err := os.ReadFile(filepath.Join(bin, SumName))
		if want := hex.EncodeToString(sum[:]) + "\n"; err != nil || string(got) != want {
			t.Fatalf("the digest file holds %q (%v), want the copy's %q", got, err, want)
		}
		root, err := os.OpenRoot(bin)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		if runs, err := confine.IsRunnable(root, HookName); err != nil || !runs {
			t.Fatalf("the installed copy is not executable: %v", err)
		}
	}

	if !install("first") {
		t.Fatal("the first setup wrote nothing")
	}
	check("first")

	before := w.writes
	if install("first") || w.writes != before {
		t.Errorf("a second setup with the same binary wrote %d files", w.writes-before)
	}

	if !install("second") {
		t.Fatal("a changed binary wrote nothing")
	}
	check("second")
}
