package standin

import (
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// worker is a fleet's worker run by the Engine's pool: it notes its first
// argument in the file SKEIN_STANDIN_WORKER_RUNS and its pid in
// SKEIN_STANDIN_WORKER_PID, then runs until it is asked to end. It ends
// SKEIN_STANDIN_WORKER_LINGER_MS after that ask, so a pool that starts
// the next worker without waiting for this one's end has two alive.
func worker(s sys, args []string) (int, bool) {
	if runs := s.env("SKEIN_STANDIN_WORKER_RUNS"); runs != "" && len(args) > 0 {
		if err := appendLine(runs, args[0]); err != nil {
			return failed(s, err)
		}
	}
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM, os.Interrupt)
	if pid := s.env("SKEIN_STANDIN_WORKER_PID"); pid != "" {
		if err := os.WriteFile(pid, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			return failed(s, err)
		}
	}
	<-end
	if ms, err := strconv.Atoi(s.env("SKEIN_STANDIN_WORKER_LINGER_MS")); err == nil {
		<-time.After(time.Duration(ms) * time.Millisecond)
	}
	return 0, true
}
