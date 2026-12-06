package proc

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// The proc_info call, as libproc's proc_pid_rusage makes it (sys/proc_info.h).
const (
	sysProcInfo       = 336 // SYS_proc_info
	procInfoPIDRusage = 9   // PROC_INFO_CALL_PIDRUSAGE
	rusageInfoV4      = 4   // RUSAGE_INFO_V4
	physFootprintAt   = 72  // ri_phys_footprint: 16 bytes of uuid, then seven uint64s
)

// Footprint is pid's physical footprint, the ledger Activity Monitor shows
// and the number macOS sums (D20). A process skein may not inspect, such as
// one of root's, is an error: unread, never 0.
func Footprint(pid int) (int64, error) {
	var buf [512]byte // rusage_info_v4 is 296 bytes
	_, _, errno := syscall.Syscall6(sysProcInfo, procInfoPIDRusage, uintptr(pid), rusageInfoV4, 0,
		uintptr(unsafe.Pointer(&buf[0])), 0) //nolint:gosec // the buffer outlives the call
	if errno != 0 {
		return 0, errno
	}
	return int64(binary.LittleEndian.Uint64(buf[physFootprintAt:])), nil //nolint:gosec // a byte count fits
}
