package main

import "os"

// peakKiB is unread on Windows: a finished child's usage there holds times,
// not memory (#3458).
func peakKiB(*os.ProcessState, string) (int64, bool) { return 0, false }
