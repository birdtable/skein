package door

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The inbox's calls are refused, each with its status, where they can't be
// kept: a fleet not owned (404), a request of another contract (409), and
// an owned fleet whose rows keep no inbox (500, naming it).
//
// What it costs when this fails: a note the Engine could not hold is
// answered as held, and waits nowhere.
func TestTheDoorRefusesAnInboxItCantKeep(t *testing.T) {
	t.Parallel()
	h := Handler(&keeper{})
	c := strconv.Itoa(spec.ContractVersion)
	note := `{"contract":` + c + `,"project":"acme","machine":"box","agent":"builder-2","id":"send-1","at":"2026-12-07T09:00:00Z","from":"hub","text":"hi"}`
	ask := `{"contract":` + c + `,"project":"acme","machine":"box","agent":"builder-2","ids":["send-1"],"at":"2026-12-07T09:00:00Z"}`
	for _, r := range []struct {
		what, path, body string
		status           int
	}{
		{"a note for a fleet not owned", InboxHoldPath, strings.Replace(note, `"acme"`, `"tidy"`, 1), http.StatusNotFound},
		{"a read of a fleet not owned", InboxHeldPath, strings.Replace(ask, `"acme"`, `"tidy"`, 1), http.StatusNotFound},
		{"a note of another contract", InboxHoldPath, strings.Replace(note, `"contract":`+c, `"contract":`+strconv.Itoa(spec.ContractVersion+1), 1), http.StatusConflict},
		{"a note where the fleet keeps no inbox", InboxHoldPath, note, http.StatusInternalServerError},
		{"a read where the fleet keeps no inbox", InboxHeldPath, ask, http.StatusInternalServerError},
		{"a hand where the fleet keeps no inbox", InboxHandPath, ask, http.StatusInternalServerError},
		{"a drop where the fleet keeps no inbox", InboxDropPath, ask, http.StatusInternalServerError},
	} {
		code, body := call(t, h, http.MethodPost, r.path, r.body)
		if code != r.status {
			t.Errorf("%s: %d %s, want %d", r.what, code, body, r.status)
		}
		if code == http.StatusInternalServerError && !strings.Contains(body, errNoInbox.Error()) {
			t.Errorf("%s does not say why: %s", r.what, body)
		}
	}
}
