package spec

// A JobMachine is what skein job asks of the machine it runs on: its slots,
// the room on its disk and in its memory, the program a command line names, and a line on the
// end of hatch's clock file. The machine adapter fills it, so the package
// that decides who gets a slot imports none of it.
type JobMachine interface {
	Slots
	// Disk is the free space of the volume the folder state is on: Unread,
	// never 0, where the system did not say (R5).
	Disk(state string) DiskReading
	// Memory is the machine's memory now: a figure the system did not say is
	// nil, never 0 (R5).
	Memory() MemoryReading
	// Program is the full path of the program a command line's first word
	// names, or the lookup's error.
	Program(name string) (string, error)
	// AppendLine adds a line to the file at path, another program's, which
	// must be there already.
	AppendLine(path, line string) error
}

var jobMachineSeat seat //nolint:gochecknoglobals // the build's wiring seam, as WiredConfigFiles's; each binary's init fills it

// RegisterJobMachine wires m as the build's machine for skein job, and
// returns a function that puts back what was wired before.
func RegisterJobMachine(m JobMachine) (restore func()) { return jobMachineSeat.put(m) }

// WiredJobMachine is the wired machine, or ErrNotRegistered.
func WiredJobMachine() (JobMachine, error) {
	return seated[JobMachine](&jobMachineSeat, "the machine's job slots")
}
