package door

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The inbox's calls open the fleet's database by name, owned or not: a
// note held opens it to write, as a ledger line does, so a fleet with no
// database is given one (here rows that keep no inbox), while a read of it
// is no note and a hand or a drop of it nothing to do. They are refused,
// each with its status, where they can't be kept: a request of another
// contract (409), and a fleet whose rows keep no inbox (500, naming it).
//
// What it costs when this fails: a note the Engine could not hold is
// answered as held, and waits nowhere, or a fleet the Engine does not own
// is told its notes can't be kept when its database is there.
func TestTheDoorRefusesAnInboxItCantKeep(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := strconv.Itoa(spec.ContractVersion)
	note := `{"contract":` + c + `,"project":"acme","machine":"box","agent":"builder-2","id":"send-1","at":"2026-12-07T09:00:00Z","from":"hub","text":"hi"}`
	ask := `{"contract":` + c + `,"project":"acme","machine":"box","agent":"builder-2","ids":["send-1"],"at":"2026-12-07T09:00:00Z"}`
	for _, r := range []struct {
		what, path, body string
		status           int
	}{
		{"a note for a fleet with no database", InboxHoldPath, strings.Replace(note, `"acme"`, `"tidy"`, 1), http.StatusInternalServerError},
		{"a read of a fleet with no database", InboxHeldPath, strings.Replace(ask, `"acme"`, `"tidy"`, 1), http.StatusOK},
		{"a hand in a fleet with no database", InboxHandPath, strings.Replace(ask, `"acme"`, `"tidy"`, 1), http.StatusOK},
		{"a drop in a fleet with no database", InboxDropPath, strings.Replace(ask, `"acme"`, `"tidy"`, 1), http.StatusOK},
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
		if r.path == InboxHeldPath && code == http.StatusOK && !strings.Contains(body, `"notes":[]`) {
			t.Errorf("%s answers notes: %s", r.what, body)
		}
	}
	if !slices.Equal(k.opened, []string{"tidy"}) {
		t.Errorf("opened to write %q, want tidy once, for its note alone", k.opened)
	}
}
