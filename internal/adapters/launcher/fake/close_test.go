package fake

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// R3, D7: a close takes the caller's proof. A session that is not settled
// is refused with Settled.Check's words, and stays held, whatever the
// launcher is.
func TestCloseSettledRefusesAnUnsettledSession(t *testing.T) {
	ctx := context.Background()
	f := New()
	h, err := f.Start(ctx, "acme", "builder-2", spec.Command{Argv: []string{"claude"}})
	if err != nil {
		t.Fatal(err)
	}
	zero, one := 0, 1
	for name, s := range map[string]spec.Settled{
		"dirty":      {Agent: "builder-2", Dirty: &one, Unpushed: &zero, StoodDown: true},
		"unpushed":   {Agent: "builder-2", Dirty: &zero, Unpushed: &one, StoodDown: true},
		"unread":     {Agent: "builder-2", StoodDown: true},
		"not stood":  {Agent: "builder-2", Dirty: &zero, Unpushed: &zero},
		"no reading": {},
	} {
		err := f.CloseSettled(ctx, h, time.Second, s)
		if !errors.Is(err, spec.ErrNotSettled) || err.Error() != s.Check().Error() {
			t.Errorf("%s: %v, want Check's words %v", name, err, s.Check())
		}
		if hold, _, _ := f.State(ctx, h); hold.Is != spec.HoldHeld {
			t.Errorf("%s: a refused close let the session go: %+v", name, hold)
		}
	}
	if slicesHas(f.Calls, "close") {
		t.Errorf("a refused close reached the launcher: %v", f.Calls)
	}
	ok := spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}
	if err := f.CloseSettled(ctx, h, time.Second, ok); err != nil {
		t.Fatal(err)
	}
	if hold, _, _ := f.State(ctx, h); hold.Is != spec.HoldGone {
		t.Errorf("a settled close left it held: %+v", hold)
	}
}

func slicesHas(calls []string, verb string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, verb) {
			return true
		}
	}
	return false
}
