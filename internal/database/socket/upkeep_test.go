package socket_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An order of upkeep out of an agent's session is refused with a reason, and
// nothing is done for it, but for the newest backup's name, which changes
// nothing; a person's reaches the upkeep.
//
// What it costs when this fails: an agent's mistake restores over a database,
// or an agent's doctor can't say how old the newest backup is.
func TestAnAgentsOrderOfUpkeepIsRefused(t *testing.T) {
	t.Parallel()
	var done []string
	orders := socket.Orders(func(_ context.Context, _ string, m spec.DatabaseMessage) spec.DatabaseAnswer {
		done = append(done, m.Name)
		return spec.DatabaseAnswer{}
	})
	order := func(name, agent string) spec.DatabaseAnswer {
		b, err := json.Marshal(spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, spec.DatabaseUpkeepPath+"machine", strings.NewReader(string(b)))
		if agent != "" {
			r.Header.Set(spec.DatabaseAgentHeader, agent)
		}
		w := httptest.NewRecorder()
		orders.ServeHTTP(w, r)
		var a spec.DatabaseAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatalf("%s came to %s: %v", name, w.Body, err)
		}
		return a
	}
	for _, name := range spec.DatabaseUpkeep() {
		a := order(name, "builder-2")
		if name == "LastBackup" {
			if a.Refused != nil {
				t.Errorf("an agent's %s was refused: %s", name, a.Refused.Text)
			}
			continue
		}
		if a.Refused == nil || !strings.Contains(a.Refused.Text, "builder-2") {
			t.Errorf("an agent's %s came to %+v, want it refused, naming the agent", name, a.Refused)
		}
	}
	if !slices.Equal(done, []string{"LastBackup"}) {
		t.Fatalf("an agent's orders did %v, want LastBackup alone", done)
	}
	done = nil
	for _, name := range spec.DatabaseUpkeep() {
		if a := order(name, ""); a.Refused != nil {
			t.Errorf("a person's %s was refused: %s", name, a.Refused.Text)
		}
	}
	if !slices.Equal(done, spec.DatabaseUpkeep()) {
		t.Errorf("a person's orders did %v, want each", done)
	}
}
