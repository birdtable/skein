package floor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster/contract"
	policy "github.com/birdtable/skein/internal/kernel/spec/floor"
)

// floorer is a runtime that keeps a managed file, holding got (nil for no
// file) or failing to read it with fail.
type floorer struct {
	got  []byte
	fail error
}

func (floorer) Floor(context.Context, policy.Values) (policy.Written, error) {
	return policy.Written{}, errors.New("a start never writes the floor")
}

func (f floorer) CheckFloor(_ context.Context, _ policy.Values) (policy.Check, error) {
	if f.fail != nil {
		return policy.Check{}, f.fail
	}
	return policy.Compare("/etc/acme/managed.json", want, f.got, f.got != nil), nil
}

// want is the managed file the floor's values give, as the fake renders it.
var want = []byte("{\"allowManagedHooksOnly\": true}\n") //nolint:gochecknoglobals // the fake's file, read by the fake and the test

// A start with the roster's floor on reads the managed file and goes on
// whatever it finds. With the file the values give, the floor part holds
// its digest twice, the file's and the values', and nothing is said. With
// the file absent, or changed, or unread, or a runtime that keeps none,
// the start still goes on, the part says so, and the plan's finding and the
// brief's line name it. With the floor off, nothing is read and no part is
// recorded.
//
// What it costs when this fails: a start stops at a machine whose managed
// file a person has not installed yet, or a dropped floor goes into the
// version as one in force and nobody is told.
func TestAStartChecksTheFloorAndGoesOn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	v := contract.FloorOf(false).Values
	digest := policy.Digest(want)

	f, err := Start(ctx, true, floorer{got: want}, v)
	if err != nil || f.Part == nil || f.Part.Kind != contract.FloorKind || f.Part.Digest != digest || f.Part.ValueDigest != digest ||
		f.Part.Mode != string(policy.Present) || f.Finding != "" || f.Brief != "" {
		t.Errorf("the floor in force: %+v %+v %v, want a floor part with the file's digest %s and no finding", f, f.Part, err, digest)
	}

	for name, c := range map[string]struct {
		rt       any
		mode     string
		got      string
		finding  string
		briefing string
	}{
		"absent":     {floorer{}, "absent", "", "the managed file /etc/acme/managed.json is not there", "is dropped"},
		"changed":    {floorer{got: []byte("{}\n")}, "different", policy.Digest([]byte("{}\n")), "is not the floor's", "was changed"},
		"unread":     {floorer{fail: errors.New("permission denied")}, "unread", "", "could not be read (permission denied)", "is unread"},
		"no floorer": {struct{}{}, "unread", "", "the runtime keeps no managed file", "is unread"},
	} {
		f, err := Start(ctx, true, c.rt, v)
		if err != nil {
			t.Errorf("%s: the start was refused (%v), and the floor refuses none", name, err)
		}
		if f.Part == nil || f.Part.Mode != c.mode || f.Part.Digest != c.got {
			t.Errorf("%s: the floor part %+v, want mode %s and digest %q", name, f.Part, c.mode, c.got)
		}
		if !strings.Contains(f.Finding, c.finding) || !strings.HasSuffix(f.Finding, "the start goes on") || !strings.Contains(f.Brief, c.briefing) {
			t.Errorf("%s: finding %q, brief %q", name, f.Finding, f.Brief)
		}
	}

	if f, err := Start(ctx, false, floorer{fail: errors.New("read")}, v); err != nil || f.Part != nil || f.Finding != "" {
		t.Errorf("the floor off: %+v %v, want nothing read and no part", f, err)
	}
}
