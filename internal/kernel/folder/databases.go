package folder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Databases names the databases d's state folder holds, as skein-database's client takes them: each
// fleet's in the folders' order, and the machine's last.
func Databases(d paths.Dirs) ([]string, error) {
	entries, err := Entries(d.State)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("which databases there are can't be read: %w", err)
	}
	var out []string
	add := func(name, path string) error {
		_, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("whether there is a database at %s can't be read: %w", path, err)
		}
		out = append(out, name)
		return nil
	}
	for _, e := range entries {
		path, err := d.FleetDatabase(e.Name())
		if err != nil || !e.IsDir() {
			continue // no fleet has that name
		}
		if err := add("fleet-"+e.Name(), path); err != nil {
			return nil, err
		}
	}
	path, err := d.MachineDatabase()
	if err != nil {
		return nil, err
	}
	return out, add(spec.MachineDatabaseName, path)
}

// HasDatabase is whether d's state folder holds fleet's database. It opens
// nothing.
func HasDatabase(d paths.Dirs, fleet string) (bool, error) {
	path, err := d.FleetDatabase(fleet)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("whether there is a database at %s can't be read: %w", path, err)
	}
	return true, nil
}
