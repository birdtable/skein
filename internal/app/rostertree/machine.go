package rostertree

// machine.toml read from its file: the trusted read and the Doc are the
// kernel's and the wired reader's, and what the keys mean is domain/roster's.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// maxMachine is the most read of machine.toml: a person's file of a few
// dozen lines.
const maxMachine = 1 << 20

// machines is each machine.toml this process read, kept while the file and
// its folder stand: every command the Engine's worker serves reads it, some
// more than once, and each read walks its folders for their owners.
var machines fingerprint.Kept[string, domainroster.Machine] //nolint:gochecknoglobals // the process's memory of what it read, guarded inside

// ReadMachine reads machine.toml from path, spec.ErrNoMachineFile where none
// is there. A key it does not know is told as BuildMachine says. What it read
// is kept while the file and its folder stand, and handed back without a
// second read; no caller may change it.
func ReadMachine(path string) (domainroster.Machine, error) {
	files, err := oneLoad()
	if err != nil {
		return domainroster.Machine{}, err
	}
	return readMachine(files, path)
}

// readMachine is ReadMachine through files, the reader of the load it is
// part of.
func readMachine(files spec.ConfigFiles, path string) (domainroster.Machine, error) {
	return machines.Get(path, func(began time.Time) (domainroster.Machine, fingerprint.Print, error) {
		var none fingerprint.Print
		st, err := files.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return domainroster.Machine{}, none, spec.ErrNoMachineFile
		}
		if err != nil {
			return domainroster.Machine{}, none, err
		}
		if st.Size() > maxMachine {
			return domainroster.Machine{}, none, fmt.Errorf("%s: %d bytes, more than the %d this reader takes", path, st.Size(), maxMachine)
		}
		seen := fingerprint.Take(files.Stat, began, []string{path, filepath.Dir(path)})
		b, err := files.Read(path, maxMachine)
		if err != nil {
			return domainroster.Machine{}, none, err
		}
		c, err := ParseMachine(path, b)
		return c, seen, err
	})
}

// ParseMachine is machine.toml's bytes, read and checked. path is for the
// errors only.
func ParseMachine(path string, b []byte) (domainroster.Machine, error) {
	doc, err := tomllines.Doc(path, domainroster.LevelMachine.String(), b)
	if err != nil {
		return domainroster.Machine{}, err
	}
	return domainroster.BuildMachine(doc)
}

// ReadMachineView is machine.toml at path as the view is handed it. No file
// is spec.ErrNoMachineFile, and a file that does not read is its error.
func ReadMachineView(path string) (spec.MachineFileView, error) {
	c, err := ReadMachine(path)
	if err != nil {
		return spec.MachineFileView{}, err
	}
	return c.ForView(), nil
}

// versions is the version of each machine.toml this process read, kept as
// machines keeps what it says.
var versions fingerprint.Kept[string, string] //nolint:gochecknoglobals // the process's memory of what it read, guarded inside

// MachineVersion is the version of the machine.toml at path as it is now,
// the one a sweep's ledger line names. The file is judged at each call, and
// read again where it or its folder moved or where it is refused, so a
// refusal is the read's own.
func MachineVersion(path string) (string, error) {
	files, err := oneLoad()
	if err != nil {
		return "", err
	}
	read := func() (string, error) {
		b, err := files.Read(path, maxMachine)
		if err != nil {
			return "", err
		}
		return retain.Version(b), nil
	}
	fresh := false
	v, err := versions.Get(path, func(began time.Time) (string, fingerprint.Print, error) {
		fresh = true
		seen := fingerprint.Take(files.Stat, began, []string{path, filepath.Dir(path)})
		v, err := read()
		return v, seen, err
	})
	if err != nil || fresh || files.Judge(path) == nil {
		return v, err
	}
	return read()
}
