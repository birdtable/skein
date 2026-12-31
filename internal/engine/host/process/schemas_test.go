package process

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// schemaDB is a database that says its layout, or why it can't.
type schemaDB struct {
	FleetDatabase
	at   spec.DatabaseSchema
	fail error
}

func (d schemaDB) DatabaseSchema(context.Context) (spec.DatabaseSchema, error) { return d.at, d.fail }

// Each database the Engine knows is said, the machine's first: an open one
// with its layout or why it could not be read, and one that is not open as
// not open, which the read neither opens nor counts as a use.
//
// What it costs when this fails: doctor leaves out a fleet whose database
// closed when idle, says it holds 0 tables, or keeps every quiet fleet's
// database open by asking.
func TestEachDatabaseSaysItsLayoutOrThatItIsNotOpen(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	file := roster(t, "skein.toml")
	for _, name := range []string{"tidy", "acme", "bare", "idle"} {
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
	}
	at := spec.DatabaseSchema{Version: 5, Tables: 31}
	f.mu.Lock()
	f.dbs["acme"] = schemaDB{FleetDatabase: f.dbs["acme"], at: at}
	f.dbs["tidy"] = schemaDB{FleetDatabase: f.dbs["tidy"], at: at, fail: errors.New("the disk is away")}
	f.used["idle"] = time.Now().Add(-time.Hour)
	f.refused["gone"] = unkept{name: "gone", why: "its roster is not there"}
	f.mu.Unlock()
	if got := f.CloseIdle(time.Now(), 30*time.Minute, func(string, ...any) {}); !slices.Equal(got, []string{"idle"}) {
		t.Fatalf("closed %q, want idle alone", got)
	}
	before := dbs.said()
	got, err := f.DatabaseSchemas(t.Context())
	want := []spec.HeldSchema{
		{Database: "machine"},
		{Database: "fleet-acme", Open: true, Schema: at},
		{Database: "fleet-bare", Open: true, Unread: "this database does not say its record's version"},
		{Database: "fleet-gone", Unread: "its roster is not there"},
		{Database: "fleet-idle"},
		{Database: "fleet-tidy", Open: true, Unread: "the disk is away"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the layouts\n%+v (%v), want\n%+v", got, err, want)
	}
	if after := dbs.said(); !slices.Equal(after, before) {
		t.Errorf("the read opened or closed a database: %q, want %q", after, before)
	}
}
