package guard

import (
	"strings"
	"testing"
)

// TestEveryGuardsKindDecidesItsFailure holds R9 as a value: each Tool declares
// a kind, and its own Decide, run on its own unreadable probe, answers the way
// the kind says. A declaration alone never passes it.
//
// What it costs when this fails: a closed guard that cannot read its input
// lets the call through, or an open one blocks every tool call on a
// reading that is only a record (R9).
func TestEveryGuardsKindDecidesItsFailure(t *testing.T) {
	check := func(t *testing.T, tl Tool) {
		t.Helper()
		if tl.Kind == KindUnset {
			t.Fatalf("tool %q has no kind", tl.Name)
		}
		d, ok := tl.Unreadable()
		if !ok {
			t.Fatalf("tool %q has no Unreadable probe", tl.Name)
		}
		switch tl.Kind {
		case Closed:
			if !d.Deny || d.Reason == "" {
				t.Errorf("tool %q is Closed but answered %+v on an unreadable input: it must refuse with a reason", tl.Name, d)
			}
		case Open:
			if d.Deny || d.Reason == "" {
				t.Errorf("tool %q is Open but answered %+v on an unreadable input: it must allow with an unread note", tl.Name, d)
			}
		}
	}
	names := map[string]bool{}
	for _, tl := range Tools {
		names[tl.Name] = true
		check(t, tl)
	}
	for _, want := range []string{"ask", "gate"} {
		if !names[want] {
			t.Errorf("Tools lacks %q", want)
		}
	}
}

// A Tool with no kind is KindUnset, a literal Tool has no unreadable probe
// and says so, and NewTool refuses a zero Kind by name.
//
// What it costs when this fails: a guard added without saying how it fails
// is taken as open or closed by accident, and R9 holds only on paper.
func TestAToolWithoutAKindOrAProbeIsRefused(t *testing.T) {
	if (Tool{Name: "bare"}).Kind != KindUnset {
		t.Fatal("the zero Kind must be KindUnset")
	}
	if _, ok := (Tool{Name: "bare", Kind: Closed}).Unreadable(); ok {
		t.Error("a Tool built as a literal has no probe, and must say so")
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "no kind") {
			t.Errorf("NewTool with a zero Kind must refuse by name, got %v", r)
		}
	}()
	NewTool("bare", Kind(0), "Bash", Gate, GateInput{})
}

// The closed tool-call guards are the ask guard on the question tool and the
// gate on the shell tools, and no other.
//
// What it costs when this fails: a runtime adapter that cannot register the
// hook names the wrong guards as the ones it cannot hold, or a new closed
// guard ships without its adapter saying so.
func TestClosedToolsAreAskAndGate(t *testing.T) {
	got := ClosedTools()
	if got["gate"] != ShellTools || got["ask"] != AskTool || len(got) != 2 {
		t.Errorf("ClosedTools = %v", got)
	}
}
