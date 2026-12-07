package main

import "testing"

var plantRuns int //nolint:gochecknoglobals // planted

// A planted flake, taken out again: red every fourth run.
func TestZZPlantedFlake(t *testing.T) { //nolint:paralleltest // planted: it counts its own runs
	plantRuns++
	if plantRuns%4 == 0 {
		t.Error("planted")
	}
}

// A planted fuzz failure, taken out again: any input over two bytes.
func FuzzZZPlanted(f *testing.F) {
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 2 {
			t.Error("planted")
		}
	})
}
