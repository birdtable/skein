package machine

// The machine's memory, cores and boot as go-proc reads them (A-31, #3543):
// memory.Read and load.Online read the platform's figures, on Linux from
// /proc and sysfs, on macOS from its sysctls and on Windows from its system
// calls, with no gopsutil and so no purego. What stays skein's is the policy
// over those figures: the three pressure words, PSI's 10% thresholds, memory
// in use where the system gives it, and a figure not given left nil and
// said, never 0 (R5). Which pressure the kernel gave is read from the
// reading itself: a level is macOS's, stall figures Linux's. Memory in use is
// the one figure still decided by the system's name, until go-proc's reading
// gives it.

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/birdtable/go-proc/load"
	"github.com/birdtable/go-proc/memory"
)

// platformMemory is go-proc's reading of this machine's memory (A-31).
func platformMemory() (memory.Reading, error) { return memory.Read() }

// onlineCores is go-proc's count of this machine's cores online.
func onlineCores() (int, error) { return load.Online() }

// psiStalled is the share of the last ten seconds, in percent, past which a
// stall on memory raises the pressure word: some task stalled is elevated,
// every task stalled is high.
const psiStalled = 10

// darwinLevel is macOS's kern.memorystatus_vm_pressure_level in Info's
// words: 1 normal, 2 warn, 4 critical, and "" for a level skein does not know.
func darwinLevel(level int) string {
	switch level {
	case 1:
		return PressureNormal
	case 2:
		return PressureElevated
	case 4:
		return PressureHigh
	}
	return ""
}

// darwin is runtime.GOOS on macOS, where memory in use is not given.
const darwin = "darwin"

// usedUnread is what Info says of memory in use on macOS, which gives it
// only through the Mach host calls.
const usedUnread = "memory in use: macOS gives it only through the Mach host calls"

// readMemory is go-proc's reading of this machine.
func readMemory(i *Info) {
	r, err := platformMemory()
	fill(i, r, err, runtime.GOOS)
}

// fill puts the reading r, or the error that stopped it, into i, by skein's
// words for goos. A figure r does not give is nil in i and a line in Unread;
// boot time's line starts "boot time:", which a crash's check reads.
func fill(i *Info, r memory.Reading, err error, goos string) {
	if err != nil {
		i.Unread = append(i.Unread, "memory: "+err.Error(), "boot time: "+err.Error())
		return
	}
	i.RAM = int64(r.Total) //nolint:gosec // a machine's memory fits
	if r.Available != nil {
		avail := int64(*r.Available) //nolint:gosec // bytes of memory fit
		i.Available = &avail
		if goos != darwin {
			used := i.RAM - avail
			i.Used = &used
		}
	}
	if r.SwapUsed != nil {
		swap := int64(*r.SwapUsed) //nolint:gosec // bytes of swap fit
		i.Swap = &swap
	}
	i.Pressure = pressureWord(r.Pressure)
	if r.Pressure.Known && i.Pressure == "" {
		i.Unread = append(i.Unread, "kern.memorystatus_vm_pressure_level: level "+strconv.Itoa(r.Pressure.Level)+" is no level skein knows")
	}
	if !r.Boot.IsZero() {
		boot := r.Boot.UTC()
		i.Boot = &boot
	}
	for _, u := range r.Unread {
		if why, ok := strings.CutPrefix(u, "Boot: "); ok {
			u = "boot time: " + why
		}
		i.Unread = append(i.Unread, u)
	}
	if goos == darwin {
		i.Unread = append(i.Unread, usedUnread)
	}
}

// pressureWord is the kernel's pressure p as one of Info's three words, ""
// when the kernel gave none or a level skein does not know: macOS gives a
// level, 1 or more, and Linux stall figures with no level.
func pressureWord(p memory.Pressure) string {
	switch {
	case !p.Known:
		return ""
	case p.Level != 0:
		return darwinLevel(p.Level)
	case p.Full10 > psiStalled:
		return PressureHigh
	case p.Some10 > psiStalled:
		return PressureElevated
	}
	return PressureNormal
}

// size is the machine's online cores, whatever skein's own affinity, and its
// total memory, and what of either could not be read.
func size() (cores int, total int64, unread []string) {
	cores, err := onlineCores()
	if err != nil {
		unread = append(unread, "online cpus: "+err.Error())
	}
	if r, err := platformMemory(); err != nil {
		unread = append(unread, "total memory: "+err.Error())
	} else {
		total = int64(r.Total) //nolint:gosec // a machine's memory fits
	}
	return cores, total, unread
}
