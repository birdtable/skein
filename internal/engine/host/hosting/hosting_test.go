package hosting_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hands records what it was asked to carry out.
type hands struct {
	running map[string]bool
	unread  error
	fails   string
	carried []string
}

func (h *hands) Running(context.Context) (map[string]bool, error) { return h.running, h.unread }

func (h *hands) Carry(_ context.Context, a spec.HostAction) (string, error) {
	h.carried = append(h.carried, a.Do+" "+a.Agent)
	if a.Agent == h.fails {
		return "", errors.New("no")
	}
	return "done", nil
}

func given(lines ...string) []spec.HostAction {
	var out []spec.HostAction
	for _, l := range lines {
		do, agent, _ := strings.Cut(l, " ")
		out = append(out, spec.HostAction{Project: "acme", Do: do, Agent: agent})
	}
	return out
}

func TestOnlyWhatIsNotAlreadySoIsCarriedOut(t *testing.T) {
	t.Parallel()
	h := &hands{running: map[string]bool{"hub": true, "builder-1": true}}
	got := hosting.Apply(t.Context(), h, given(
		"start hub", "start builder-2",
		"sleep builder-1", "park builder-3",
		// builder-1 was just put to sleep and builder-2 just started
		"start builder-1", "start builder-2"))
	want := []string{"start builder-2", "sleep builder-1", "start builder-1"}
	if !slices.Equal(h.carried, want) {
		t.Errorf("carried out %q, want %q", h.carried, want)
	}
	if len(got) != 6 || got[0].Did != "hub runs here already" || got[3].Did != "builder-3 does not run here" {
		t.Errorf("outcomes = %+v", got)
	}
}

func TestAFailedActionStopsNoOther(t *testing.T) {
	t.Parallel()
	h := &hands{fails: "builder-1"}
	got := hosting.Apply(t.Context(), h, given("start builder-1", "start builder-2", "paint hub"))
	if want := []string{"start builder-1", "start builder-2"}; !slices.Equal(h.carried, want) {
		t.Errorf("carried out %q, want %q", h.carried, want)
	}
	if got[0].Err == nil || got[1].Err != nil || got[2].Err == nil {
		t.Errorf("outcomes = %+v", got)
	}
}

func TestAnUnreadMachineStartsNothing(t *testing.T) {
	t.Parallel()
	unread := errors.New("the list is unread")
	h := &hands{unread: unread}
	got := hosting.Apply(t.Context(), h, given("start hub", "park builder-1"))
	if want := []string{"park builder-1"}; !slices.Equal(h.carried, want) {
		t.Errorf("carried out %q, want %q", h.carried, want)
	}
	if !errors.Is(got[0].Err, unread) {
		t.Errorf("the start's error = %v, want the unread reading", got[0].Err)
	}
}
