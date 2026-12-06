package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A home is counted for the subagents and hook events it holds, and
// compared with the default's by count and name alone. A home with none says
// what the default has; a default with none says nothing; a home it could
// not read says so, and is never 0.
//
// What it costs when this fails: a licence's missing subagents go unsaid, or
// a home that was not read is reported as empty.
func TestAHomeIsComparedWithTheDefaultByCountsAlone(t *testing.T) {
	def, work := t.TempDir(), t.TempDir()
	put(t, filepath.Join(def, "agents", "scout.md"), "made up")
	put(t, filepath.Join(def, "agents", "writer.md"), "made up")
	put(t, filepath.Join(def, "settings.json"), `{"hooks":{"Stop":[],"PreToolUse":[],"SessionStart":[]}}`)
	d, w := ReadFeatures(def), ReadFeatures(work)
	if d.Agents != 2 || d.Hooks != 3 || w.Agents != 0 || w.Hooks != 0 {
		t.Fatalf("default %+v, work %+v", d, w)
	}
	got := strings.Join(Differs("work", d, w), "\n")
	for _, want := range []string{"the work home has no agents/ (the default has 2)", "the work home has no hooks in settings.json (the default has 3)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := Differs("work", w, d); len(n) != 0 {
		t.Errorf("a default with none, compared: %v", n)
	}

	put(t, filepath.Join(work, "settings.json"), "{not json")
	w = ReadFeatures(work)
	if w.HooksUnread == "" || w.Hooks != 0 {
		t.Fatalf("a settings.json that is not JSON: %+v", w)
	}
	got = strings.Join(Differs("work", d, w), "\n")
	if !strings.Contains(got, "hooks were not read") || strings.Contains(got, "no hooks") {
		t.Errorf("an unread file:\n%s", got)
	}
}

// The policy file is found by its name and never opened: skein opens no credential.
func TestThePolicyFileIsFoundAndNotOpened(t *testing.T) {
	dir := t.TempDir()
	if has, un := HasPolicy(dir); has || un != "" {
		t.Errorf("an empty home: %v %q", has, un)
	}
	put(t, filepath.Join(dir, PolicyFile), "{")
	if has, un := HasPolicy(dir); !has || un != "" {
		t.Errorf("a home with the file: %v %q", has, un)
	}
}
