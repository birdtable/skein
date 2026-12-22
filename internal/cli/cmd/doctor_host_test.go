package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doctorWarnings is what doctor warns of for the roster at p.
func doctorWarnings(p *project) string {
	return strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
}

// on a WSL machine whose clones are on a Windows drive, doctor warns
// with the fix; off WSL it reads no wsl.conf and says nothing.
//
// What it costs when this fails: git and its locks run slow on a drive and
// doctor said nothing, or doctor warns a Mac about a Windows drive.
func TestDoctorWarnsOfAClonesOnAWindowsDriveUnderWSL(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and the machine reader
	// the drives are mounted under a folder of the test's own, as wsl.conf's
	// [automount] root can move them, so no folder under /mnt is made or read
	mount := isolate.TempDir(t)
	if !strings.HasPrefix(mount, "/") {
		t.Skip("wsl.conf names a folder from /, and none is here") //nolint:forbidigo // tests.admission.5: a native Windows build is never a WSL machine
	}
	home := filepath.Join(mount, "c", "skein")
	p := newProject(t, strings.Replace(twoAgentsOnTmux(), "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = '"+home+"'\n", 1))
	was := MachineInfo
	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.Yes; return i })
	read := 0
	swap(t, &WSLConf, func(string) ([]byte, error) {
		read++
		return []byte("[automount]\nroot = " + mount + "\n[boot]\nsystemd=true\n"), nil
	})
	if w := doctorWarnings(p); !strings.Contains(w, "clone is on a Windows drive ("+home) || !strings.Contains(w, "git clone it again under ~") {
		t.Errorf("a clone on a Windows drive:\n%s", w)
	}
	if read == 0 {
		t.Error("wsl.conf was not read under WSL")
	}

	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.No; return i })
	read = 0
	if w := doctorWarnings(p); strings.Contains(w, "Windows drive") || read != 0 {
		t.Errorf("off WSL: read %d times, warnings:\n%s", read, w)
	}
}

// R9: a wsl.conf doctor cannot read is unread, never "systemd is off".
//
// What it costs when this fails: a person is told to edit a file as root
// for a setting that was never read.
func TestDoctorSaysSystemdIsUnreadWhenWSLConfCannotBeRead(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and the machine reader
	p := newProject(t, twoAgentsOnTmux())
	was := MachineInfo
	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.Yes; return i })
	swap(t, &WSLConf, func(string) ([]byte, error) { return nil, errors.New("permission denied") })
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if u := strings.Join(r.Unread, "\n"); !strings.Contains(u, "systemd: /etc/wsl.conf: permission denied") {
		t.Errorf("unread:\n%s", u)
	}
	if w := strings.Join(r.Warnings, "\n"); strings.Contains(w, "systemd is off") {
		t.Errorf("an unread conf was called systemd off:\n%s", w)
	}
}

func twoAgentsOnTmux() string { return strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1) }
