//go:build windows

package machine

// Windows' memory, swap, boot and cores, from gopsutil (#3461): go-proc
// reads memory and cores on Linux and macOS alone. Windows keeps no memory
// pressure level and no load average, so the pressure is said as unread and
// left "", never a number, and the memory guard reads memory alone. gopsutil
// is linked on Windows alone, which a repo test holds.

import (
	"time"

	"github.com/birdtable/go-proc/memory"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
)

// noPressure is the line for the pressure Windows does not keep.
const noPressure = "Pressure: Windows keeps no memory pressure level"

// platformMemory is this machine's memory as gopsutil reads it, in
// go-proc's shape, so fill reads it as it reads Linux's and macOS's.
func platformMemory() (memory.Reading, error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return memory.Reading{}, err
	}
	avail := v.Available
	r := memory.Reading{Total: v.Total, Available: &avail, Unread: []string{noPressure}}
	if s, err := mem.SwapMemory(); err != nil {
		r.Unread = append(r.Unread, "SwapUsed: "+err.Error())
	} else {
		used := s.Used
		r.SwapUsed = &used
	}
	switch b, err := host.BootTime(); {
	case err != nil:
		r.Unread = append(r.Unread, "Boot: "+err.Error())
	case b == 0:
		r.Unread = append(r.Unread, "Boot: gopsutil gave no boot time")
	default:
		r.Boot = time.Unix(int64(b), 0) //nolint:gosec // seconds since 1970 fit
	}
	return r, nil
}

// onlineCores is this machine's logical cores, as gopsutil counts them.
func onlineCores() (int, error) { return cpu.Counts(true) }

// kernelVersion answers none: skein run on Windows itself, not inside WSL,
// has no Linux kernel, so it is not WSL (wsl.go).
func kernelVersion() (version []byte, none bool, err error) { return nil, true, nil }
