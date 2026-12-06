package pin

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// A launch names the hook binary by its fixed path in the state folder's
// bin, never by a bare name, and refuses a bin that is not absolute; the
// session's environment carries the digest setup wrote beside it, and a
// missing or malformed digest file is an error, never "".
//
// What it costs when this fails: a hook runs whatever skein-hook the PATH
// finds first, or a session's version names a digest no binary has.
func TestPin(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "state", "bin")
	got, err := Command(bin + string(filepath.Separator))
	if err != nil || got != filepath.Join(bin, "skein-hook") || !filepath.IsAbs(got) {
		t.Errorf("Command(%s): %q, %v; want the absolute %s", bin, got, err, filepath.Join(bin, "skein-hook"))
	}
	for _, rel := range []string{"", "bin", filepath.Join("state", "bin")} {
		if got, err := Command(rel); err == nil {
			t.Errorf("Command(%q) is %q, want a refusal", rel, got)
		}
	}

	sum := strings.Repeat("ab", 32)
	d, err := Digest(fstest.MapFS{SumName: {Data: []byte(sum + "\n")}, Name: {Data: []byte("binary")}})
	if err != nil || d != sum {
		t.Errorf("the digest: %q, %v; want %s", d, err, sum)
	}
	if k, v := Env(d); k != "SKEIN_HOOK_DIGEST" || v != sum {
		t.Errorf("the env: %s=%s", k, v)
	}
	for name, fsys := range map[string]fstest.MapFS{
		"no digest file": {Name: {Data: []byte("binary")}},
		"an empty one":   {SumName: {Data: nil}},
		"a short one":    {SumName: {Data: []byte("abc\n")}},
		"upper case":     {SumName: {Data: []byte(strings.ToUpper(sum) + "\n")}},
		"two lines":      {SumName: {Data: []byte(sum + "\n" + sum + "\n")}},
	} {
		if d, err := Digest(fsys); err == nil || d != "" {
			t.Errorf("%s: %q, %v; want an error and no digest", name, d, err)
		}
	}
}
