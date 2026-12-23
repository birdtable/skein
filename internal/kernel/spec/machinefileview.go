package spec

import "errors"

// MachineFileView is machine.toml as the view is handed it: its cap, its
// [profiles] and its [accounts] homes, read by the machine file's reader
// (rostertree.ReadMachineView), so the view imports no Host code. A machine with no
// machine.toml is ErrNoMachineFile.
type MachineFileView struct {
	Cap      *int
	Profiles map[string]MachineProfile
	Homes    []ExtraHome
}

// MachineProfile is one of machine.toml's [profiles], each size as written
// and as read: a RAM of "auto" is this machine's, and reads as no size.
type MachineProfile struct {
	RAM, Reserve Size
	Cores        *int // nil is this machine's
	Headroom     float64
	Swap         string
}

// ErrNoMachineFile is a machine with no machine.toml: read, and none
// written.
var ErrNoMachineFile = errors.New("no machine.toml")
