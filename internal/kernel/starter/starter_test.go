package starter

import "testing"

// Every name is a file the embed holds, and a name nobody wrote is none.
//
// What it costs when this fails: a starter kind is listed that carries no
// bytes, and a project that names it gets an empty kind.
func TestEveryNameIsCarried(t *testing.T) {
	t.Parallel()
	for _, n := range Names() {
		if b, ok := File(n); !ok || len(b) == 0 {
			t.Errorf("%s: carried %v, %d bytes", n, ok, len(b))
		}
	}
	if _, ok := File("orchestrator"); ok {
		t.Error("a starter nobody wrote")
	}
}
