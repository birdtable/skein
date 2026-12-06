package write

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/words"
)

// Every call of the Write API is NotServed, saying it is not served: never a
// nil that reads as a write made (ruling 80).
//
// What it costs when this fails: a form records an event, or applies a
// fleet action, that nothing wrote.
func TestNotServedYet(t *testing.T) {
	ctx := context.Background()
	var api API = NotYet{}
	_, record := api.Record(ctx, "acme.deploy", Fields(`{"ok":true}`), Keys{Agent: "builder-2"})
	_, facts := api.Facts(ctx, "acme", "", []Fact{{Kind: "acme.deploy"}})
	_, command := api.Command(ctx, Command{Action: words.ActStart, Args: []string{"builder-2"}})
	for call, err := range map[string]error{"Record": record, "Facts": facts, "Command": command} {
		var ns *NotServed
		if !errors.As(err, &ns) || ns.Call != call || !strings.Contains(err.Error(), "is not served") {
			t.Errorf("%s: %v, want NotServed saying it is not served", call, err)
		}
	}
}
