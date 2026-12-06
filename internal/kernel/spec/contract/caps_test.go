package contract

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// rewriting is the recorded runtime with what it holds of output-rewrite
// set: holds, whether its Caps says it rewrites a tool's output.
type rewriting struct {
	recorded
	holds bool
}

func (r *rewriting) Caps() spec.CapabilitySet {
	caps := r.recorded.Caps()
	if r.holds {
		caps[spec.CapOutputRewrite] = true
	}
	return caps
}

// rewriteCase is a case of a runtime that can rewrite or can't, as can
// says, whose Caps holds output-rewrite as holds says.
func rewriteCase(can spec.Tri, holds bool) RuntimeCase {
	r := &rewriting{holds: holds}
	return RuntimeCase{Runtime: r, Ran: func() []string { return r.ran }, Typed: func() []string { return r.typed },
		Session: spec.SessionRef{Runtime: "recorded", ID: "0f1e2d3c-4b5a-4968-8776-655443322110"}, Rewrites: can}
}

// A runtime that can't rewrite a tool's output lacks output-rewrite, and
// plan and doctor say redaction at the tool call is off for it, naming it;
// one that can holds it and is told nothing. A runtime that holds the flag
// but can't rewrite, or lacks it but can, breaks the promise (G-529).
//
// What it costs when this fails: a second runtime that can't rewrite a
// tool's output runs with redaction at the tool call silently off, and a
// secret a tool printed reaches the model.
func TestOutputRewriteCap(t *testing.T) {
	t.Parallel()
	t.Run("can't rewrite, so warned", func(t *testing.T) {
		t.Parallel()
		Runtime(t, func(*testing.T) RuntimeCase { return rewriteCase(spec.No, false) })
		w := spec.OutputRewriteOff("recorded", rewriteCase(spec.No, false).Runtime.Caps())
		if !strings.Contains(w, "redaction at the tool call is off for recorded") {
			t.Errorf("plan's warning for a runtime without output-rewrite: %q", w)
		}
	})
	t.Run("rewrites, so not warned", func(t *testing.T) {
		t.Parallel()
		Runtime(t, func(*testing.T) RuntimeCase { return rewriteCase(spec.Yes, true) })
	})
	for _, c := range []struct {
		name  string
		can   spec.Tri
		holds bool
	}{
		{"holds the flag but can't rewrite", spec.No, true},
		{"lacks the flag but rewrites", spec.Yes, false},
	} {
		if rewriteMiss(rewriteCase(c.can, c.holds)) == "" {
			t.Errorf("%s: the promise passed it", c.name)
		}
	}
	if rewriteMiss(rewriteCase(spec.Unread, true)) != "" {
		t.Error("a case that does not say whether its runtime rewrites was held to it")
	}
}
