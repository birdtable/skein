package door

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The bindings' calls open the fleet's database by name, owned or not, as
// the launches' do: a put or a move opens it to write, while a read of a
// fleet with no database answers none. They are refused, each with its
// status, where they can't be kept: a request of another contract (409),
// and a fleet whose rows keep no bindings (500, naming it). Each call it
// reads takes in its fleet's unsent events first, a read of a fleet with no
// database too.
//
// What it costs when this fails: an adopt or a stop is told its binding
// was kept when it was not, and status reads the agent as another session;
// or a read of a fleet with no database reads as unread instead of none; or
// a start reads its agent's binding before the session start sent ahead of
// it is taken in, sees none, and resumes a session another account holds.
func TestTheDoorRefusesABindingItCantKeep(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := strconv.Itoa(spec.DoorVersion)
	binding := `{"contract":` + c + `,"binding":{"schema":2,"project":"acme","agent":"builder-2","sessionId":"s-1","pid":null,"at":"2026-12-07T09:00:00Z"}}`
	move := `{"contract":` + c + `,"project":"acme","from":"builder-2","to":"builder-3"}`
	ask := `{"contract":` + c + `,"project":"acme","name":"builder-2"}`
	tidy := func(s string) string { return strings.Replace(s, `"acme"`, `"tidy"`, 1) }
	for _, r := range []struct {
		what, path, body string
		status           int
	}{
		{"a binding for a fleet with no database", BindingPutPath, tidy(binding), http.StatusInternalServerError},
		{"a binding read of a fleet with no database", BindingReadPath, tidy(ask), http.StatusOK},
		{"a binding of another contract", BindingPutPath, strings.Replace(binding, `"contract":`+c, `"contract":`+strconv.Itoa(spec.DoorVersion+1), 1), http.StatusConflict},
		{"a binding where the fleet keeps none", BindingPutPath, binding, http.StatusInternalServerError},
		{"a move where the fleet keeps none", BindingMovePath, move, http.StatusInternalServerError},
		{"a binding read where the fleet keeps none", BindingReadPath, ask, http.StatusInternalServerError},
	} {
		code, body := call(t, h, http.MethodPost, r.path, r.body)
		if code != r.status {
			t.Errorf("%s: %d %s, want %d", r.what, code, body, r.status)
		}
		if code == http.StatusInternalServerError && !strings.Contains(body, errNoBindings.Error()) {
			t.Errorf("%s does not say why: %s", r.what, body)
		}
		if code == http.StatusOK && (strings.Contains(body, `"found":true`) || strings.Contains(body, `"sessionId":"s`)) {
			t.Errorf("%s answers a binding: %s", r.what, body)
		}
	}
	if want := []string{"tidy", "tidy", "acme", "acme", "acme"}; !slices.Equal(k.taken, want) {
		t.Errorf("took in %q, want each call's fleet before it is answered: %q", k.taken, want)
	}
	if !slices.Equal(k.opened, []string{"tidy"}) {
		t.Errorf("opened to write %q, want tidy once, for its binding alone", k.opened)
	}
}
