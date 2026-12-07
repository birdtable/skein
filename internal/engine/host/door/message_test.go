package door

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// delivering is a keeper whose Host delivers: a message for builder-2 goes
// into its session, one for lead waits for another machine with no outbox
// here, and acme is the one fleet it owns.
type delivering struct {
	*keeper
	took []spec.HostMessage
}

func (d *delivering) Deliver(_ context.Context, project string, m spec.HostMessage) (spec.HostMessage, error) {
	if project != "acme" {
		return m, fmt.Errorf("%q is %w by this engine", project, ErrNotOwned)
	}
	d.took = append(d.took, m)
	if m.To == "lead" {
		return m, fmt.Errorf("lead runs on other: %w", spec.ErrNoOutbox)
	}
	m.Delivered, m.Session = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC), "s-1"
	return m, nil
}

// A message is read as every call is and handed to the Host whole, which
// answers it delivered into its session; one with no id or receiver is
// refused before it is handed over (400), one for another machine's agent
// where this one keeps no outbox is a conflict (409), one for a fleet not
// owned 404; and a keeper with no Host's delivery answers no message at all.
//
// What it costs when this fails: a message the engine took is answered as
// refused, or a message it can't place is answered as if it were a fault of
// the engine's.
func TestAMessageIsHandedToTheHost(t *testing.T) {
	t.Parallel()
	k := &delivering{keeper: &keeper{}}
	h := Handler(k)
	msg := func(project, id, to string) string {
		return fmt.Sprintf(`{"contract":%d,"project":%q,"id":%q,"from":"hub","to":%q,"text":"take the next ticket","at":"2026-12-07T08:59:00Z"}`,
			spec.ContractVersion, project, id, to)
	}
	code, body := call(t, h, http.MethodPost, spec.EngineMessagePath, msg("acme", "m1", "builder-2"))
	if code != http.StatusOK || !strings.Contains(body, `"delivered":"2026-12-07T09:00:00Z","session":"s-1"`) ||
		len(k.took) != 1 || k.took[0].Text != "take the next ticket" || k.took[0].From != "hub" || k.took[0].ID != "m1" {
		t.Errorf("a message for builder-2: %d %s, took %+v", code, body, k.took)
	}
	for _, c := range []struct {
		what, body string
		status     int
	}{
		{"a message with no id", msg("acme", "", "builder-2"), http.StatusBadRequest},
		{"a message to no one", msg("acme", "m2", ""), http.StatusBadRequest},
		{"a message for another machine's agent", msg("acme", "m3", "lead"), http.StatusConflict},
		{"a message for a fleet not owned", msg("tidy", "m4", "hub"), http.StatusNotFound},
		{"a message of another contract", strings.Replace(msg("acme", "m5", "hub"), fmt.Sprintf(`"contract":%d`, spec.ContractVersion), `"contract":0`, 1), http.StatusConflict},
	} {
		if code, body := call(t, h, http.MethodPost, spec.EngineMessagePath, c.body); code != c.status {
			t.Errorf("%s: %d %s, want %d", c.what, code, body, c.status)
		}
	}
	if len(k.took) != 2 {
		t.Errorf("handed to the Host: %+v, want builder-2's and lead's alone", k.took)
	}
	if code, _ := call(t, Handler(&keeper{}), http.MethodPost, spec.EngineMessagePath, msg("acme", "m1", "builder-2")); code == http.StatusOK {
		t.Error("a keeper with no Host's delivery answered a message")
	}
}
