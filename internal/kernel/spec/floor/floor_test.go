package floor_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec/floor"
)

// fakeRuntime is a made-up runtime whose managed policy is one JSON file in
// a folder of its own.
type fakeRuntime struct{ dir string }

var _ floor.Floorer = fakeRuntime{}

func (r fakeRuntime) path() string { return filepath.Join(r.dir, "managed-settings.json") }

func render(v floor.Values) []byte {
	b, err := json.Marshal(map[string]bool{
		"managedHooksOnly":     v.ManagedHooksOnly,
		"allowBypass":          v.AllowBypass,
		"telemetryLocked":      v.TelemetryLocked,
		"skeinWritesThisFloor": true,
	})
	if err != nil {
		panic(err)
	}
	return append(b, '\n')
}

func (r fakeRuntime) Floor(_ context.Context, v floor.Values) (floor.Written, error) {
	b := render(v)
	if err := os.WriteFile(r.path(), b, 0o600); err != nil {
		return floor.Written{}, err
	}
	return floor.Written{Path: r.path(), Digest: floor.Digest(b)}, nil
}

func (r fakeRuntime) CheckFloor(_ context.Context, v floor.Values) (floor.Check, error) {
	got, err := os.ReadFile(r.path())
	if errors.Is(err, fs.ErrNotExist) {
		return floor.Compare(r.path(), render(v), nil, false), nil
	}
	if err != nil {
		return floor.Check{}, err
	}
	return floor.Compare(r.path(), render(v), got, true), nil
}

// #1858: a runtime's floor round-trips: before it is written
// the managed file is absent; Floor writes it and says where and its
// digest; CheckFloor of the same values then reads it present, its digest
// Floor's. A file changed in one byte, its length the same, reads as
// different with both digests, and so does the floor of other values.
//
// What it costs when this fails: a managed policy someone edited reads as
// the one skein wrote, and the runtime runs without the floor it says it
// has.
func TestFloorRoundTripsAndAChangeIsDifferent(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := fakeRuntime{dir: t.TempDir()}
	v := floor.Values{ManagedHooksOnly: true, TelemetryLocked: true}

	if c, err := r.CheckFloor(ctx, v); err != nil || c.State != floor.Absent || c.Got != "" || c.Want == "" {
		t.Fatalf("before Floor: %+v %v, want absent with only the digest it would write", c, err)
	}

	w, err := r.Floor(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	if w.Path != r.path() || w.Digest != floor.Digest(render(v)) {
		t.Errorf("Floor wrote %+v, want %s with its digest", w, r.path())
	}
	c, err := r.CheckFloor(ctx, v)
	if err != nil || c.State != floor.Present || c.Path != w.Path || c.Want != w.Digest || c.Got != w.Digest {
		t.Errorf("after Floor: %+v %v, want present at %s with Floor's digest on both sides", c, err, w.Path)
	}

	b, err := os.ReadFile(w.Path)
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), b...)
	i := len(changed) / 2
	changed[i] ^= 0x01
	if err := os.WriteFile(w.Path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = r.CheckFloor(ctx, v)
	if err != nil || c.State != floor.Different || c.Want != w.Digest || c.Got != floor.Digest(changed) || c.Got == c.Want {
		t.Errorf("one byte changed, the length the same: %+v %v, want different with both digests", c, err)
	}

	if _, err := r.Floor(ctx, v); err != nil {
		t.Fatal(err)
	}
	other := floor.Values{ManagedHooksOnly: true, AllowBypass: true, TelemetryLocked: true}
	if c, err := r.CheckFloor(ctx, other); err != nil || c.State != floor.Different || c.Got != w.Digest || c.Want != floor.Digest(render(other)) {
		t.Errorf("the floor of other values: %+v %v, want different, got the written digest", c, err)
	}
}
