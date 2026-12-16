package read

import (
	"strings"
	"testing"
)

// floor reads false when a project leaves it out and true when it sets it;
// a machine that sets it locks it, and a project cannot unset the lock,
// which is a finding at the project's line; a value that is not a bool is
// a finding.
//
// What it costs when this fails: a solo developer gets the bank control
// switched on over their own runtime settings, or a project quietly turns
// off a floor its machine was set to hold.
func TestFloorKey(t *testing.T) {
	t.Parallel()
	read := func(level, src string) Floor {
		t.Helper()
		f, finds, err := FloorOf(level, level+".toml", []byte(src))
		if err != nil || len(finds) != 0 {
			t.Fatalf("%s %q: %v %v", level, src, err, finds)
		}
		return f
	}
	solo, _ := ResolveFloor(read(MachineLevel, ""), read(Project, "name = \"acme\"\n"))
	if solo.On || solo.Set {
		t.Errorf("the solo case, floor left out everywhere: %+v, want off", solo)
	}
	set := read(Project, "name = \"acme\"\nfloor = true\n")
	if on, _ := ResolveFloor(Floor{}, set); !on.On || on.At.Line != 2 || on.At.Level != Project {
		t.Errorf("a project that sets floor = true: %+v", on)
	}
	lock := read(MachineLevel, "floor = true\n")
	if !lock.Locked {
		t.Errorf("a machine's floor is not locked: %+v", lock)
	}
	got, finds := ResolveFloor(lock, read(Project, "floor = false\n"))
	if !got.On || got.At.Level != MachineLevel || len(finds) != 1 || finds[0].At.Level != Project || !strings.Contains(finds[0].Text, "locks it") {
		t.Errorf("a project unsetting the machine's lock: %+v, %v", got, finds)
	}
	if got, finds := ResolveFloor(lock, Floor{}); !got.On || len(finds) != 0 {
		t.Errorf("a locked machine and a silent project: %+v, %v", got, finds)
	}
	if _, finds, err := FloorOf(Project, "skein.toml", []byte("floor = \"yes\"\n")); err != nil || len(finds) != 1 || finds[0].At.Line != 1 {
		t.Errorf("floor = \"yes\": %v, %v, want one finding at line 1", finds, err)
	}
}
