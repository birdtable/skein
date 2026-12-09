package proc

import goproc "github.com/birdtable/go-proc/proc"

// Elevated is whether this process runs with the system's full rights, as
// go-proc reads it: an effective user id of 0 on Unix, and on Windows a
// token Windows reads as elevated (R6).
func Elevated() bool { return goproc.Elevated() }
