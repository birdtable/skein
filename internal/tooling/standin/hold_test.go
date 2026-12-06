package standin

import (
	"testing"
	"time"
)

// A folder nothing removes, as a test killed before its cleanup leaves it,
// does not keep its hold running (#3844).
func TestAHoldOnAFolderNeverRemovedEndsAtItsBound(t *testing.T) { //nolint:paralleltest // serial: it sets holdBound
	was := holdBound
	holdBound = time.Second
	t.Cleanup(func() { holdBound = was })
	dir, done := t.TempDir(), make(chan struct{})
	go func() {
		defer close(done)
		hold(sys{}, []string{holdArg, dir})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the hold still runs 10 s on, with a bound of 1 s")
	}
}
