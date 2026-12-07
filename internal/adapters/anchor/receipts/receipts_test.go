package receipts_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/anchor/receipts"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A receipt kept reads back as it was, is never written twice, and a name
// that leaves the folder reads nothing.
func TestAReceiptIsKeptOnce(t *testing.T) {
	t.Parallel()
	f := receipts.Folder(filepath.Join(isolate.TempDir(t), "anchors", "acme"))
	r := spec.Receipt{
		Head: spec.Head{Seq: 3, Hash: "abc"}, Anchor: "made-up",
		At: time.Date(2026, 12, 7, 9, 0, 0, 5, time.UTC), Proof: []byte("signed"),
	}
	name, err := f.Keep(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r) {
		t.Errorf("read %+v, kept %+v", got, r)
	}
	if _, err := f.Keep(t.Context(), r); err == nil {
		t.Error("the same receipt was written over")
	}
	if _, err := f.Read("../acme/" + name); err == nil {
		t.Error("a name that leaves the folder was read")
	}
}
