package seam

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a second launcher under one name replaces
// the first without a word, or a chain asks its sources in another order.
func TestARegistryKeepsOrderAndRefusesADuplicate(t *testing.T) {
	var r Registry[int]
	r.MustAdd("b", 2).MustAdd("a", 1)
	if err := r.Add("a", 9); err == nil {
		t.Fatal("a second a was taken")
	}
	if err := r.Add("", 9); err == nil {
		t.Fatal("an empty name was taken")
	}
	if v, ok := r.Get("a"); !ok || v != 1 {
		t.Errorf("a is %d %v", v, ok)
	}
	if _, ok := r.Get("c"); ok {
		t.Error("c is there")
	}
	if !slices.Equal(r.Names(), []string{"b", "a"}) || !slices.Equal(r.All(), []int{2, 1}) {
		t.Errorf("%v %v", r.Names(), r.All())
	}
	defer func() {
		if recover() == nil {
			t.Error("MustAdd took a duplicate")
		}
	}()
	r.MustAdd("b", 3)
}

type edge struct{ name string }

func (edge) ParseEvent(raw []byte) (spec.Event, error) { return spec.Event{Raw: raw}, nil }

func (e edge) Encode(event string, r spec.Reply, w io.Writer) error {
	_, err := fmt.Fprintf(w, "%s %s %s", e.name, event, r.Deny)
	return err
}

// A hook reaches its runtime by the runtime's name, and a name no runtime
// was added under is a typed error that says which ones this build carries
// (#919).
//
// What it costs when this fails: skein hook for a runtime the build does
// not carry answers nothing, or answers in another runtime's shape.
func TestEdgeRuntimeSeam(t *testing.T) {
	var e EdgeRuntimes
	if err := e.Add("claude", edge{"claude"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Add("claude", edge{"other"}); err == nil {
		t.Error("a second claude was taken")
	}
	rt, err := e.Runtime("claude")
	var b strings.Builder
	if err != nil || rt.Encode("PreToolUse", spec.Reply{Deny: "no"}, &b) != nil || b.String() != "claude PreToolUse no" {
		t.Errorf("claude is %v, %v, and wrote %q", rt, err, b.String())
	}
	_, err = e.Runtime("codex")
	var unknown *UnknownRuntimeError
	if !errors.As(err, &unknown) || unknown.Name != "codex" || err.Error() != `no runtime "codex": this build carries claude` {
		t.Errorf("an unknown runtime is %v", err)
	}
	var none EdgeRuntimes
	if _, err := none.Runtime("claude"); err == nil || err.Error() != `no runtime "claude": this build carries none` {
		t.Errorf("no runtime at all is %v", err)
	}
}
