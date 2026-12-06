package codex

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Probe reads the fake's version, and a version outside the machine's pin
// is refused with the pin named: below it, above it, or at an end, which is
// taken. An empty pin takes any version; a version or a pin end that is not
// a dotted version of numbers is refused, never read as a guess.
//
// What it costs when this fails: a codex whose flags or stream skein has
// never read starts agents, and its sessions are read wrong or not at all,
// with nothing that says the version was the cause.
func TestProbe(t *testing.T) {
	fake(t)
	ctx := context.Background()
	pin := Pin{Min: "0.40.0", Max: "0.46"}
	for _, c := range []struct {
		name, version string
		pin           Pin
		refused       error
	}{
		{"in the pin", "0.44.2", pin, nil},
		{"at its lower end", "0.40.0", pin, nil},
		{"at its upper end, a missing number as 0", "0.46.0", pin, nil},
		{"below it", "0.39.9", pin, ErrOutsidePin},
		{"above it", "0.46.1", pin, ErrOutsidePin},
		{"above an open lower end", "0.47.0", Pin{Max: "0.46.0"}, ErrOutsidePin},
		{"below an open upper end", "0.10.0", Pin{Min: "0.40.0"}, ErrOutsidePin},
		{"any, for no pin", "9.0.0", Pin{}, nil},
		{"a pre-release", "0.46.0-alpha.1", pin, ErrVersion},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("FAKE_CODEX_VERSION", c.version)
			v, err := Probe(ctx, t.TempDir(), c.pin)
			if !errors.Is(err, c.refused) || c.refused == nil && err != nil {
				t.Fatalf("Probe: %q, %v; want %v", v, err, c.refused)
			}
			if c.refused == nil && v != c.version {
				t.Errorf("version %q, want the fake's %q", v, c.version)
			}
			if errors.Is(c.refused, ErrOutsidePin) && (!strings.Contains(err.Error(), c.pin.String()) || !strings.Contains(err.Error(), c.version)) {
				t.Errorf("the refusal names neither the pin %q nor the version %q: %v", c.pin, c.version, err)
			}
		})
	}

	if _, err := Probe(ctx, t.TempDir(), Pin{Min: "0.40"}); err != nil {
		t.Errorf("a pin end of two numbers: %v", err)
	}
	if _, err := Probe(ctx, t.TempDir(), Pin{Min: "latest"}); err == nil || !strings.Contains(err.Error(), "lower end") {
		t.Errorf("a pin end that is not a version: %v", err)
	}
	if got := (Pin{Min: "0.40.0", Max: "0.46"}).String(); got != "0.40.0 to 0.46" {
		t.Errorf("the pin reads %q", got)
	}
}
