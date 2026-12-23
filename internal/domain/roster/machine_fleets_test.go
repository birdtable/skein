package roster

import (
	"strings"
	"testing"
)

func TestFleetFloors(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("cap = 5\n[fleets.acme]\nfloor = 3\n[fleets.tidy]\nfloor = 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Fleets["acme"].Floor != 3 || c.Fleets["tidy"].Floor != 2 || len(c.Unknown) != 0 {
		t.Fatalf("fleets = %v, unknown = %v", c.Fleets, c.Unknown)
	}
	if _, err := parseMachine("machine.toml", []byte("[fleets.acme]\nfloor = 30\n")); err != nil {
		t.Fatalf("a floor with no cap: %v", err)
	}
	for file, want := range map[string]string{
		"[fleets.acme]\nfloor = -1\n":                                   "fleets.acme: floor is -1, and a floor is 0 (none) or more",
		"cap = 4\n[fleets.acme]\nfloor = 3\n[fleets.tidy]\nfloor = 2\n": "fleets: the floors add up to 5, and cap is 4",
		"[fleets.acme]\nfloor = \"two\"\n":                              "fleets.acme.floor",
	} {
		if _, err := parseMachine("machine.toml", []byte(file)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", file, err, want)
		}
	}
}
