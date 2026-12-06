package repo

import (
	"maps"
	"slices"
	"testing"
)

// userLookupAt is the one package that may ask the OS for the user by id or
// name: the host probe, which doctor and the watch run to name the fault.
const userLookupAt = "/internal/adapters/machine"

// #3606: when opendirectoryd answers error 141, every lookup of the user
// fails, and only a reboot clears it. skein's commands take the user from
// $HOME and the uid, so stop, down and send keep working on that host: no
// package but the host probe imports os/user.
//
// What it costs when this fails: a command that looks the user up fails
// with the host, and the fleet loses its stop when it needs it most.
func TestOnlyTheHostProbeLooksUpTheUser(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	if !slices.Contains(imports[module+userLookupAt], "os/user") {
		t.Fatalf("%s does not import os/user, so this test does not read imports as it thinks", userLookupAt)
	}
	for _, pkg := range slices.Sorted(maps.Keys(imports)) {
		if pkg != module+userLookupAt && slices.Contains(imports[pkg], "os/user") {
			t.Errorf("%s imports os/user: skein's commands take the user from $HOME and the uid, and only %s asks the OS (#3606)", pkg, userLookupAt)
		}
	}
}
