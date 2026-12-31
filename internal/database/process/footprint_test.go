package process_test

import (
	"context"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The footprints are those of the databases it has open, the machine's
// first, and asking opens none.
//
// What it costs when this fails: the Engine, which opens no database, can't
// say what each one takes.
func TestTheFootprintsAreOfTheOpenDatabases(t *testing.T) {
	t.Parallel()
	o := &opener{opened: map[string]int{}}
	p := serve(t, process.Config{Databases: o, Waiting: func() (int, error) { return 0, nil },
		Footprints: func(_ context.Context, held spec.HeldDatabases) (out []spec.EngineDatabase) {
			held.WhileOpen(func(all []spec.HeldDatabase) {
				for _, h := range all {
					out = append(out, spec.EngineDatabase{Name: h.Name})
				}
			})
			return out
		}})
	for _, name := range []string{"fleet-acme", "machine"} {
		if err := p.Open(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	got, err := p.Footprints(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range got {
		names = append(names, d.Name)
	}
	if want := []string{"machine", "fleet-acme"}; !slices.Equal(names, want) {
		t.Errorf("footprints of %q, want %q", names, want)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.opened["fleet-acme"] != 1 || o.opened["machine"] != 1 || len(o.opened) != 2 {
		t.Errorf("opened %v", o.opened)
	}
}
