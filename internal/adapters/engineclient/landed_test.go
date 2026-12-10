package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Command not done yet is read with the actions its worker has done so
// far, in order, and an Engine that tells none until the end is read as
// none: the field is new, and no door number moved for it.
//
// What it costs when this fails: skein start prints nothing until its last
// agent lands, or an older Engine's answer is refused.
func TestACommandNotDoneYetCarriesWhatLanded(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		landed []spec.EngineAction
		want   int
	}{
		"two landed": {[]spec.EngineAction{{Action: "start hub", Outcome: spec.EngineActionDone}, {Action: "start lead", Outcome: spec.EngineActionDone}}, 2},
		"tells none": {nil, 0},
	} {
		addr := filepath.Join(testkit.ShortDir(t), "engine.sock")
		l := listening(t, addr)
		srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(spec.EngineQueued{Contract: spec.DoorVersion, ID: "c1", Landed: tc.landed})
		})}
		go func() { _ = srv.Serve(l) }()
		t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
		a, done, err := New(addr, Dial{}).Applied(t.Context(), "c1", 0)
		if err != nil || done || len(a.Actions) != tc.want || (tc.want > 0 && a.Actions[1].Action != "start lead") {
			t.Errorf("%s: %+v %v %v, want %d actions, not done", name, a, done, err, tc.want)
		}
	}
}
