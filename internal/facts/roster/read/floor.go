package read

// floor is the bank control: a project key, off unless the
// project sets it, so a solo developer's own runtime settings stand. The
// machine file may set it too, and a machine that sets it locks it: the
// project's own value is then a finding and the machine's stands, so a
// project cannot unset a lock its machine holds. Runtime.Floor takes the
// resolved Floor as its input.

// KeyFloor is the key that turns the floor on.
const KeyFloor = "floor"

// MachineLevel is the config level a lock is read at: machine.toml's.
const MachineLevel = "machine"

// A Floor is what one file says of floor, or, resolved, whether the floor
// is on for a project. Set is whether a file said; At is the line that said,
// the zero Source when none did. Locked is a machine's value, which a
// project's does not move.
type Floor struct {
	On     bool
	Set    bool
	Locked bool
	At     Source
}

// FloorOf reads the top-level floor of src, the file shown as show at level
// (machine or project). A file without it is not set, and off. A value that
// is not true or false is a finding, and the file reads as not set. Set in
// the machine file, it is locked.
func FloorOf(level, show string, src []byte) (Floor, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return Floor{}, nil, err
	}
	v, ok := m[KeyFloor]
	if !ok {
		return Floor{}, nil, nil
	}
	at := Source{Level: level, File: show, Line: lineOf(keyLines(src), KeyFloor)}
	on, ok := v.(bool)
	if !ok {
		return Floor{}, []Finding{{At: at, Key: KeyFloor, Text: "floor: true or false, without quotes"}}, nil
	}
	return Floor{On: on, Set: true, Locked: level == MachineLevel, At: at}, nil, nil
}

// ResolveFloor is the floor a project runs with, from its machine's file
// and its own: a machine's lock stands, and a project that sets another
// value is a finding at its own line; without a lock the project's value
// stands, and with neither the floor is off.
func ResolveFloor(machine, project Floor) (Floor, []Finding) {
	if machine.Locked {
		if project.Set && project.On != machine.On {
			return machine, []Finding{{At: project.At, Key: KeyFloor,
				Text: "floor: the machine file locks it at " + onOff(machine.On) + ", so this project's " + onOff(project.On) + " does not apply"}}
		}
		return machine, nil
	}
	return project, nil
}

// onOff is b as the file writes it.
func onOff(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
