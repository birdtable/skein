package engineclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The client reads a fleet's given configs whole where 30 of its agents have
// long deny lists, 80 KB each, more than 2 MB in one answer.
//
// What it costs when this fails: the Engine keeps a large fleet's configs
// and nothing can read them back.
func TestTheClientReadsAFleetOfLongConfigs(t *testing.T) {
	t.Parallel()
	const agents = 30
	var given spec.Given
	for i := range agents {
		given.Config = append(given.Config, spec.GivenConfig{Agent: fmt.Sprintf("builder-%d", i), Version: "v1", Effective: json.RawMessage(`{"deny":"` + strings.Repeat("a", 80_000) + `"}`), At: time.Unix(1, 0)})
	}
	l, addr := engineSocket(t)
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(spec.EngineGivenOf("acme", given))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	got, err := New(addr, Dial{}).LastGiven(t.Context(), "acme")
	if err != nil || len(got.Config) != agents {
		t.Errorf("%d configs read (%v), want %d", len(got.Config), err, agents)
	}
}
