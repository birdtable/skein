package edges

import (
	"reflect"
	"strings"
	"sync"
	"testing"
)

// freshLinks empties the adapters linked for one test and puts back what
// was there after it.
func freshLinks(t *testing.T) {
	t.Helper()
	linkMu.Lock()
	saved := links
	links = map[string]Link{}
	linkMu.Unlock()
	t.Cleanup(func() { linkMu.Lock(); links = saved; linkMu.Unlock() })
}

// Each adapter a Wrap registers is linked once, with its direction,
// protocol and R9, and Linked lists them in name order: an adapter that is
// linked and never called is still listed. A second Wrap of the same
// adapter keeps one row; a second with other values, or one with no name,
// is refused.
//
// What it costs when this fails: skein doctor --edges lists an adapter
// twice, or hides one a bank must see is linked.
func TestLinked(t *testing.T) {
	freshLinks(t)
	forge := Link{Adapter: "forge/github", Direction: "out, network", Protocol: "gh over HTTPS, read-only", R9: "closed at the gate"}
	proc := Link{Adapter: "proc", Direction: localExecAndFiles, Protocol: "ps", R9: "open: unknown state, never idle"}
	cswap := Link{Adapter: "account/cswap", Direction: "in, local file", Protocol: "file read", R9: "closed for a start when declared and unreadable"}
	var wg sync.WaitGroup
	for _, l := range []Link{forge, proc, cswap, forge, proc} {
		wg.Go(func() {
			if err := Register(l); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, want := Linked(), []Link{cswap, forge, proc}; !reflect.DeepEqual(got, want) {
		t.Errorf("linked:\n got %+v\nwant %+v", got, want)
	}

	other := forge
	other.R9 = "open"
	if err := Register(other); err == nil || !strings.Contains(err.Error(), "forge/github is linked twice") {
		t.Errorf("forge/github linked again with another R9: %v", err)
	}
	if err := Register(Link{Adapter: " ", Direction: "out"}); err == nil {
		t.Error("an adapter with no name was linked")
	}
	if got := Linked(); len(got) != 3 || got[1] != forge {
		t.Errorf("a refused link changed the list: %+v", got)
	}
}
