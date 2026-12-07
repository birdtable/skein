package edges_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type rowsOf []spec.SpoolEvent

func (r *rowsOf) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	*r = append(*r, events...)
	return nil
}

// What the machine's database is sent of a call is redacted as the spool's
// line is: a URL's password and query never reach the row.
//
// What it costs when this fails: a credential in a URL is kept in the
// database for good.
func TestARecordedCallIsRedactedBeforeItIsSent(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var rows rowsOf
	b := &spool.Batch{To: &rows}
	r := &edges.Recorder{Append: func(e spec.SpoolEvent) error { return b.AppendMachine(t.Context(), d, e) }}
	if err := r.Call("ntfy", "send", "https://hub:hunter2@example.com/topic?auth=sesame", func() (edges.Sent, error) { return edges.Sent{}, nil }); err != nil {
		t.Fatal(err)
	}
	b.Flush(t.Context())
	if len(rows) != 1 {
		t.Fatalf("%d rows were sent, want the call's one", len(rows))
	}
	sent, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"hunter2", "sesame"} {
		if strings.Contains(string(sent), secret) {
			t.Errorf("the row holds %q: %s", secret, sent)
		}
	}
	if !strings.Contains(string(sent), "example.com") {
		t.Errorf("the row names no target: %s", sent)
	}
}
