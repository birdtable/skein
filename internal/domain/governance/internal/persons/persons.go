// Package persons decides whether the record keeps per-person metrics
// (ruling 11, 11.1). It is two booleans in and one out, and a locked
// machine wins whatever the project says.
package persons

// On is whether per-person metrics are kept. project is the project's
// record.persons; machineLockedOff is machine.toml's [locked] persons =
// false. A key nobody set is false, so the switch is off by default.
func On(project, machineLockedOff bool) bool {
	return project && !machineLockedOff
}
