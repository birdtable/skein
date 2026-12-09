package read

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The four starter kinds are carried, each read as a kind's Doc named as no
// file holds it, and a name that is no starter gives none.
//
// What it costs when this fails: a small project's kind reads as nothing,
// or a starter's file stops parsing, and every one-file project that names
// it loses its settings.
func TestStarters(t *testing.T) {
	t.Parallel()
	if got := Starters(); !slices.Equal(got, []string{"builder", "e2e", "lead", "reviewer"}) {
		t.Fatalf("the starters are %v", got)
	}
	for _, name := range Starters() {
		d, ok, err := StarterDoc(name)
		if !ok || err != nil {
			t.Fatalf("%s: carried %v, read %v", name, ok, err)
		}
		if d.Path != "skein's starter "+name || d.Level != "kind" || d.Missing {
			t.Errorf("%s reads as %q at %q (missing %v)", name, d.Path, d.Level, d.Missing)
		}
		if v, ok := d.Lookup("effort"); !ok || v.Kind != spec.ValueString || v.Str == "" || v.Line == 0 {
			t.Errorf("%s: its effort reads as %+v", name, v)
		}
	}
	if _, ok := Starter("orchestrator"); ok {
		t.Error("a starter nobody wrote")
	}
	if _, ok, err := StarterDoc("orchestrator"); ok || err != nil {
		t.Errorf("a starter nobody wrote reads: %v, %v", ok, err)
	}
}

// Every starter is a few lines that read as a kind's file, says what it
// is, and asks for nothing run refuses: an instance of a kind with
// worktree = true is refused until skein makes its worktree (B-223).
//
// What it costs when this fails: a project that uses the starter reviewer
// gets an instance that can never start.
func TestNoStarterAsksForWhatRunRefuses(t *testing.T) {
	t.Parallel()
	for _, name := range Starters() {
		b, ok := Starter(name)
		if !ok {
			t.Fatalf("%s: no starter", name)
		}
		if n := settingLines(b); n > 8 {
			t.Errorf("%s is %d lines of keys", name, n)
		}
		if !strings.HasPrefix(string(b), "# skein's starter "+name) {
			t.Errorf("%s does not say what it is", name)
		}
		d, _, err := StarterDoc(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v, ok := d.Lookup("worktree"); ok && v.Kind == spec.ValueBool && v.Bool {
			t.Errorf("the starter %s sets worktree = true, which run refuses", name)
		}
	}
}

// settingLines is the lines of src that are neither blank nor a comment.
func settingLines(src []byte) int {
	n := 0
	for line := range strings.SplitSeq(string(src), "\n") {
		if l := strings.TrimSpace(line); l != "" && l[0] != '#' {
			n++
		}
	}
	return n
}
