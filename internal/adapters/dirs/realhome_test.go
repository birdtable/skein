package dirs

import (
	"os"
	"path/filepath"
	"testing"
)

// #3519: a home behind a link, read through Read, carries its real folder,
// so Tilde gives ~/git for a path under that folder, and a home that is no
// link carries none. Since A-05 the kernel resolves no link itself, and the
// real folder is read here, once, where Dirs is built.
//
// What it costs when this fails: a folder under a linked home, as a home
// under /tmp or /var on a Mac is, is written into skein.toml as an absolute
// path, and the roster no longer moves with the home.
func TestALinkedHomeTildesAPathUnderItsRealFolder(t *testing.T) {
	t.Parallel()
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	d, err := Read("darwin", link, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if d.Home != link || d.RealHome != target {
		t.Fatalf("home %q, real %q: want %q and %q", d.Home, d.RealHome, link, target)
	}
	for in, want := range map[string]string{
		filepath.Join(target, "git"):        "~/git",
		filepath.Join(link, "git"):          "~/git",
		target:                              "~",
		filepath.Join(target+"-not", "git"): filepath.Join(target+"-not", "git"),
	} {
		if got := d.Tilde(in); got != want {
			t.Errorf("Tilde(%q) = %q, want %q", in, got, want)
		}
	}
	if plain, err := Read("darwin", target, func(string) string { return "" }); err != nil || plain.RealHome != "" {
		t.Errorf("a home that is no link: real %q %v, want none", plain.RealHome, err)
	}
}
