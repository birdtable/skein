package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A move's plan line says the transcript's size, from the home the
// session ran in, else from any home that holds it; none found is not 0.
func TestTheTranscriptSizeComesFromTheHomeItRanIn(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	old, next := t.TempDir(), t.TempDir()
	put(t, filepath.Join(old, "projects", "-w", id+".jsonl"), strings.Repeat("x", 100))
	put(t, filepath.Join(next, "projects", "-w", id+".jsonl"), strings.Repeat("x", 7))
	c := &Claude{Homes: []Home{{Label: "new", Dir: next}, {Label: "old", Dir: old}}}
	if n, ok := c.TranscriptSize("old", id); !ok || n != 100 {
		t.Errorf("old: %d %v", n, ok)
	}
	if n, ok := c.TranscriptSize("gone", id); !ok || n == 0 {
		t.Errorf("a home with no copy: %d %v", n, ok)
	}
	if _, ok := c.TranscriptSize("old", "22222222-2222-4222-8222-222222222222"); ok {
		t.Error("a session no home holds has a size")
	}
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
