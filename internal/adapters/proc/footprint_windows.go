//go:build windows

package proc

import "github.com/shirou/gopsutil/v4/process"

// Footprint is pid's private commit, the bytes it alone holds, which Task
// Manager shows as its commit size: Windows' nearest figure to macOS's
// physical footprint and Linux's PSS (D20, #3461). A process skein may not
// open is an error: unread, never 0.
func Footprint(pid int) (int64, error) {
	p, err := process.NewProcess(int32(pid)) //nolint:gosec // a Windows pid fits in 32 bits
	if err != nil {
		return 0, err
	}
	m, err := p.MemoryInfo()
	if err != nil {
		return 0, err
	}
	return int64(m.VMS), nil //nolint:gosec // a commit fits
}
