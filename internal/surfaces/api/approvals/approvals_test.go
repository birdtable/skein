package approvals

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Every call of the Approvals API is NotServed, saying it is not served.
//
// What it costs when this fails: an empty Pending reads as nothing waiting
// on a person, or a decision reads as made when nothing recorded it.
func TestNotServedYet(t *testing.T) {
	ctx := context.Background()
	var api API = NotYet{}
	_, pending := api.Pending(ctx, Filter{Project: "acme"})
	_, decide := api.Decide(ctx, "d-1", Approve, "sha256:00", "ok")
	_, answer := api.Answer(ctx, "d-1", "yes")
	for call, err := range map[string]error{"Pending": pending, "Decide": decide, "Answer": answer} {
		var ns *NotServed
		if !errors.As(err, &ns) || ns.Call != call || !strings.Contains(err.Error(), "is not served") {
			t.Errorf("%s: %v, want NotServed saying it is not served", call, err)
		}
	}
}
