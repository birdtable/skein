package prune

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What it costs when this fails: a person sees a full disk, and doctor does
// not say which folder every fleet shares, or invites them to clear it.
func TestDoctorNamesTheSharedCachesWithTheirSize(t *testing.T) {
	t.Parallel()
	home, cache := t.TempDir(), t.TempDir()
	build := filepath.Join(cache, "go-build")
	if err := os.MkdirAll(build, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(build, "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GOMODCACHE": "off"}
	got := DoctorDisk([]string{"free: 1 GiB", "scratch and tmp, : 0 B"}, "", func(k string) string { return env[k] }, home, func() (string, error) { return cache, nil })
	want := []string{
		"free: 1 GiB",
		"GOCACHE: ",
		"Go module cache: not read: ",
		"golangci-lint cache: none at ",
		"Playwright browsers: none at ",
	}
	if len(got) != len(want) {
		t.Fatalf("lines %q", got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("line %d is %q, want it to start %q", i, got[i], want[i])
		}
	}
	if !strings.HasSuffix(got[1], build+", "+shared) {
		t.Errorf("GOCACHE's line: %q", got[1])
	}
	if cut := cacheSize(cache, 1); !strings.HasPrefix(cut, "at least ") {
		t.Errorf("a cut walk says %q", cut)
	}
}
