package standin

import (
	"fmt"
	"os"
	"strings"
)

// failed is the stand-in failing to do its own work, as fake's steps fail:
// code 125 and one line on stderr.
func failed(s sys, err error) (int, bool) {
	_, _ = fmt.Fprintln(s.errOut, "standin:", err) //nolint:errcheck // a stderr that fails has no one to tell
	return 125, true
}

// say writes a line to w and ends the call with code.
func say(w interface{ Write([]byte) (int, error) }, code int, format string, a ...any) (int, bool) {
	_, _ = fmt.Fprintf(w, format+"\n", a...) //nolint:errcheck // a reader that stops early is its own test, as the program's is
	return code, true
}

// appendLine adds line and a line end to the file at path, made when there is none.
func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: a file the test names
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		_ = f.Close() //nolint:errcheck // the write's error is the one to say
		return err
	}
	return f.Close()
}

// join is args as the shell's "$*" prints them.
func join(args []string) string { return strings.Join(args, " ") }
