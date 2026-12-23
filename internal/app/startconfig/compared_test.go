package startconfig

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// The same two configs are compared once, and any part of either that Diff
// reads is another comparison: a changed key, how it starts, and where an
// instruction file is. What a caller does to an answer stays its own.
//
// What it costs when this fails: every plan decodes every running agent's
// whole config, or a roster edit under a running fleet shows nothing.
func TestTheSameTwoConfigsAreComparedOnce(t *testing.T) {
	t.Parallel()
	was := roster.Effective{Schema: roster.EffectiveSchema, Project: "acme", Agent: "builder-2", Model: "vendor-a",
		Instructions: []roster.InstructionFile{{Level: "kind", Path: "kinds/builder.md", Digest: "0123456789"}}}
	was.Hash = was.Digested()
	b, err := was.Encode()
	if err != nil {
		t.Fatal(err)
	}
	with := func(change func(*roster.Effective)) roster.Effective {
		e := was.Clone()
		change(&e)
		e.Hash = e.Digested()
		return e
	}
	var c comparisons
	for _, s := range []struct {
		name  string
		now   roster.Effective
		field string // the one that differs, "" for none
		made  int    // comparisons so far
	}{
		{"the same", was, "", 1},
		{"the same again", was.Clone(), "", 1},
		{"another model", with(func(e *roster.Effective) { e.Model = "vendor-b" }), "model", 2},
		{"that model again", with(func(e *roster.Effective) { e.Model = "vendor-b" }), "model", 2},
		{"another start, which no hash holds", with(func(e *roster.Effective) { e.Start = "on-demand" }), "start", 3},
		{"a moved file, which no hash holds", with(func(e *roster.Effective) { e.Instructions[0].Path = "kinds/b.md" }), "instructions", 4},
		{"the first once more", was, "", 4},
	} {
		got, err := c.changes(was.Hash, b, s.now)
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if field := first(got); len(got) > 1 || field != s.field || c.made != s.made {
			t.Errorf("%s: %+v after %d comparisons, want %q after %d", s.name, got, c.made, s.field, s.made)
		}
		for i := range got {
			got[i].Field = "the caller's own"
		}
	}
	if _, err := c.changes("0123456789ab", []byte(`{"schema":99}`), was); err == nil {
		t.Error("a config of another schema was compared")
	}
}

func first(c []roster.Change) string {
	if len(c) == 0 {
		return ""
	}
	return c[0].Field
}
