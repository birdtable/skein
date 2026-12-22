package hooktoken

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/trust"
	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// servedFile is the file in the Engine's folder of the state folder that
// names the port the running Engine answers the http hook at, and that
// Engine's process.
const servedFile = "http-hook"

// A Record is where an Engine said it answers the http hook: its port, 0 for
// none, and its process. An Engine that was killed leaves its record, so a
// record is true only while the Engine that runs is that process.
type Record struct{ Port, PID int }

// Serving records under state that this process answers the http hook at
// port, or, for 0, that none does. Only the process that holds the Engine's
// lock calls it.
func Serving(state string, port int) error {
	file := filepath.Join(state, spec.EngineSocketFolder, servedFile)
	if port == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the record of the http hook's port: %w", err)
		}
		return nil
	}
	if err := fwrite.File(file, fmt.Appendf(nil, "%d %d\n", port, os.Getpid()), fwrite.Mode(0o600)); err != nil {
		return fmt.Errorf("the record of the http hook's port: %w", err)
	}
	return nil
}

// Served is the record the last Engine to answer the http hook left.
func Served(state string) (Record, error) {
	me, err := trust.Account()
	if err != nil {
		return Record{}, fmt.Errorf("the record of the http hook's port: the account this runs as can't be read: %w", err)
	}
	file := filepath.Join(state, spec.EngineSocketFolder, servedFile)
	b, err := trust.ReadOwned(file, me, true, 32)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, nil
	}
	if err != nil {
		return Record{}, fmt.Errorf("the record of the http hook's port %s: %w", file, err)
	}
	var r Record
	if _, err := fmt.Sscanf(string(b), "%d %d\n", &r.Port, &r.PID); err != nil || r.Port < 1 || r.Port > 65535 || r.PID < 1 {
		return Record{}, fmt.Errorf("the record of the http hook's port %s names no port and process", file)
	}
	return r, nil
}
