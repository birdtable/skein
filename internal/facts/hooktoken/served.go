package hooktoken

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/trust"
	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// servedFile is the file in the Engine's folder of the state folder that
// names the port the running Engine answers the http hook at.
const servedFile = "http-hook"

// Serving records under state that the Engine answers the http hook at port,
// or, for 0, at none. Only the process that holds the Engine's lock calls it.
func Serving(state string, port int) error {
	file := filepath.Join(state, spec.EngineSocketFolder, servedFile)
	if port == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the record of the http hook's port: %w", err)
		}
		return nil
	}
	if err := fwrite.File(file, []byte(strconv.Itoa(port)+"\n"), fwrite.Mode(0o600)); err != nil {
		return fmt.Errorf("the record of the http hook's port: %w", err)
	}
	return nil
}

// Served is the port the Engine last said it answers the http hook at, 0 for
// none. An Engine that was killed leaves its port here; the next one to start
// writes its own.
func Served(state string) (int, error) {
	me, err := trust.Account()
	if err != nil {
		return 0, fmt.Errorf("the record of the http hook's port: the account this runs as can't be read: %w", err)
	}
	file := filepath.Join(state, spec.EngineSocketFolder, servedFile)
	b, err := trust.ReadOwned(file, me, true, 16)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("the record of the http hook's port %s: %w", file, err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("the record of the http hook's port %s names no port", file)
	}
	return port, nil
}
