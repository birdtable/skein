package door

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The launches' calls open the fleet's database by name, owned or not, as
// the inbox's do: a put opens it to write, while a read of a fleet with no
// database answers none. They are refused, each with its status, where they
// can't be kept: a request of another contract (409), and a fleet whose
// rows keep no launches (500, naming it).
//
// What it costs when this fails: a start is told its session was kept when
// it was not, and its next start finds nothing to resume; or a fleet the
// Engine does not own can't keep what it launched.
func TestTheDoorRefusesALaunchItCantKeep(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := strconv.Itoa(spec.DoorVersion)
	launch := `{"contract":` + c + `,"project":"acme","agent":"builder-2","session":"s-1","at":"2026-12-07T09:00:00Z"}`
	instance := `{"contract":` + c + `,"project":"acme","name":"builder-1a2b","kind":"builder","at":"2026-12-07T09:00:00Z"}`
	ask := `{"contract":` + c + `,"project":"acme","name":"builder-2"}`
	tidy := func(s string) string { return strings.Replace(s, `"acme"`, `"tidy"`, 1) }
	for _, r := range []struct {
		what, path, body string
		status           int
	}{
		{"a launch for a fleet with no database", LaunchPutPath, tidy(launch), http.StatusInternalServerError},
		{"a launch read of a fleet with no database", LaunchReadPath, tidy(ask), http.StatusOK},
		{"an instance read of a fleet with no database", InstanceReadPath, tidy(ask), http.StatusOK},
		{"a launch of another contract", LaunchPutPath, strings.Replace(launch, `"contract":`+c, `"contract":`+strconv.Itoa(spec.DoorVersion+1), 1), http.StatusConflict},
		{"a launch where the fleet keeps none", LaunchPutPath, launch, http.StatusInternalServerError},
		{"an instance where the fleet keeps none", InstancePutPath, instance, http.StatusInternalServerError},
		{"a launch read where the fleet keeps none", LaunchReadPath, ask, http.StatusInternalServerError},
		{"an instance read where the fleet keeps none", InstanceReadPath, ask, http.StatusInternalServerError},
	} {
		code, body := call(t, h, http.MethodPost, r.path, r.body)
		if code != r.status {
			t.Errorf("%s: %d %s, want %d", r.what, code, body, r.status)
		}
		if code == http.StatusInternalServerError && !strings.Contains(body, errNoLaunches.Error()) {
			t.Errorf("%s does not say why: %s", r.what, body)
		}
		if code == http.StatusOK && (strings.Contains(body, `"session":"s`) || strings.Contains(body, `"kind":"b`)) {
			t.Errorf("%s answers a row: %s", r.what, body)
		}
	}
	if !slices.Equal(k.opened, []string{"tidy"}) {
		t.Errorf("opened to write %q, want tidy once, for its launch alone", k.opened)
	}
}
