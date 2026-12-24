package edges

// machineLink is how the edges' table lists the machine adapter.
var machineLink = Link{
	Adapter:   "machine",
	Direction: localExecAndFiles,
	Protocol:  "the system's own counts of memory, load and boot; machine.toml",
	R9:        "memory: closed for a start when unreadable (R4)",
}

// A Machine reads the OS's memory, pressure and boot (Info), and
// machine.toml (Config): what gates every start (R4). The types are the
// caller's, so edges imports neither adapter.
type Machine[Info, Config any] interface {
	Read() Info
	ReadConfig(path string) (Config, error)
}

// WrapMachine returns a Machine that calls m through r, one edge event per
// call, and registers machine in Linked. It holds no state of its own and
// changes no argument and no result (7.7 rule 10).
func WrapMachine[Info, Config any](m Machine[Info, Config], r *Recorder) Machine[Info, Config] {
	_ = Register(machineLink) // the same Link every time, so it cannot be refused
	return &machineEdge[Info, Config]{m: m, r: r}
}

type machineEdge[Info, Config any] struct {
	m Machine[Info, Config]
	r *Recorder
}

// Read is Machine's Read, recorded. A reading is not an error, so it is ok.
func (w *machineEdge[Info, Config]) Read() (out Info) {
	_ = w.r.Call("machine", "read", "os", func() (Sent, error) {
		out = w.m.Read()
		return Sent{}, nil
	})
	return out
}

// ReadConfig is Machine's ReadConfig, recorded.
func (w *machineEdge[Info, Config]) ReadConfig(path string) (out Config, err error) {
	err = w.r.Call("machine", "readconfig", path, func() (Sent, error) {
		out, err = w.m.ReadConfig(path)
		return Sent{}, err
	})
	return out, err
}
