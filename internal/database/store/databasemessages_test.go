//go:build cgo

package store

import (
	"reflect"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every database message names a method the store has, once.
//
// What it costs when this fails: a client is written for a read nothing
// answers, or a read renamed in the store keeps its old message.
func TestEveryDatabaseMessageNamesAReadTheStoreHas(t *testing.T) {
	t.Parallel()
	w := reflect.TypeFor[*Writer]()
	names := spec.DatabaseReads()
	for _, name := range names {
		if _, ok := w.MethodByName(name); !ok {
			t.Errorf("the message %s names no method of the store", name)
		}
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(spec.DatabaseReads()) {
		t.Error("a message is named twice")
	}
}
