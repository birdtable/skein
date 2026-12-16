package read

import (
	"strings"
	"testing"
)

// The four starter kinds are carried, each reads as a Doc of the kind
// level, and the list names exactly the files the embed holds.
//
// What it costs when this fails: a project that names a starter kind gets
// no kind, or one the reader cannot parse.
func TestStarters(t *testing.T) {
	t.Parallel()
	want := []string{"builder", "e2e", "lead", "reviewer"}
	got := Starters()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("starters = %v, want %v", got, want)
	}
	for _, name := range want {
		b, ok := Starter(name)
		if !ok {
			t.Fatalf("%s: carried false", name)
		}
		if len(b) == 0 {
			t.Fatalf("%s: carried empty", name)
		}
		d, ok, err := StarterDoc(name)
		if err != nil || !ok {
			t.Fatalf("%s: doc ok=%v err=%v", name, ok, err)
		}
		if d.Path != StarterShow(name) || d.Level != "kind" || d.Missing {
			t.Errorf("%s: doc %+v", name, d)
		}
		if len(d.Root.Keys()) == 0 {
			t.Errorf("%s: no keys read", name)
		}
	}
	if _, ok := Starter("orchestrator"); ok {
		t.Error("a starter nobody wrote")
	}
	if d, ok, err := StarterDoc("orchestrator"); ok || err != nil || d.Path != "" {
		t.Errorf("a starter nobody wrote read as %+v %v %v", d, ok, err)
	}
}

// Every starter is a few lines that read as a kind's file, says what it
// is, and asks for nothing run refuses: an instance of a kind with
// worktree = true is refused until skein makes its worktree.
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
		n := 0
		for line := range strings.SplitSeq(string(b), "\n") {
			if l := strings.TrimSpace(line); l != "" && l[0] != '#' {
				n++
			}
		}
		if n > 8 {
			t.Errorf("%s is %d lines of keys", name, n)
		}
		d, _, err := StarterDoc(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.HasPrefix(string(b), "# skein's starter "+name) {
			t.Errorf("%s does not say what it is", name)
		}
		if v, ok := d.Root.Get("worktree"); ok && v.Bool {
			t.Errorf("the starter %s sets worktree = true, which run refuses", name)
		}
	}
}
