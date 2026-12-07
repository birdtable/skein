package door

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet the engine does not own has its events kept and read all the same:
// the keeper is asked for the fleet's rows by name, and a read of a fleet
// with no database is an empty list.
//
// What it costs when this fails: the events of a fleet no watch runs are
// refused, so once no file holds them they are lost.
func TestAnEventNeedsNoOwnedFleet(t *testing.T) {
	t.Parallel()
	h := Handler(&keeper{})
	head := func(rest string) string { return fmt.Sprintf(`{"contract":%d,%s}`, spec.ContractVersion, rest) }
	one, err := json.Marshal(spec.EngineEvent{Contract: spec.ContractVersion, Event: spec.SpoolEvent{ID: "e-1", Project: "tidy"}})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := call(t, h, http.MethodPost, spec.EngineEventPath, string(one)); code != http.StatusOK {
		t.Errorf("an event of a fleet not owned: %d %s, want 200", code, body)
	}
	if code, body := call(t, h, http.MethodPost, spec.EngineEventsOfKindPath, head(`"project":"tidy","kind":"Stop"`)); code != http.StatusOK || !strings.Contains(body, `"events":[]`) {
		t.Errorf("the events of a fleet with no database: %d %s, want 200 and an empty list", code, body)
	}
	if code, body := call(t, h, http.MethodPost, spec.EngineLastHooksPath, head(`"project":"tidy"`)); code != http.StatusOK || !strings.Contains(body, `"hooks":[]`) {
		t.Errorf("the last hook events of a fleet with no database: %d %s, want 200 and an empty list", code, body)
	}
}
