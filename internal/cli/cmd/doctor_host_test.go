package cmd

import (
	"context"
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

// On a WSL machine whose clones are off the distro's own disk, doctor warns
// with the fix; off WSL it asks nothing of the folders or the service manager and says nothing.
//
// What it costs when this fails: git and its locks run slow on a drive and
// doctor said nothing, or doctor warns a Mac about a Windows drive.
func TestDoctorWarnsOfAClonesOnAWindowsDriveUnderWSL(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and the machine reader
	home := filepath.Join(isolate.TempDir(t), "c", "skein")
	p := newProject(t, strings.Replace(twoAgentsOnTmux(), "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = '"+home+"'\n", 1))
	was := MachineInfo
	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.Yes; return i })
	asked := 0
	swap(t, &HostManager, func(context.Context) spec.ManagerReading {
		asked++
		return spec.ManagerReading{System: spec.Yes, Account: spec.Yes}
	})
	swap(t, &HostVolume, func(dir string) spec.VolumeReading {
		asked++
		if strings.HasPrefix(dir, home) {
			return spec.VolumeReading{Local: spec.No, Type: "9p"}
		}
		return spec.VolumeReading{Local: spec.Yes, Type: "ext4"}
	})
	if w := doctorWarnings(p); !strings.Contains(w, "clone is not on the distro's own disk but on 9p ("+home) || !strings.Contains(w, "git clone it again under ~") || strings.Contains(w, "state folder is not on") {
		t.Errorf("a clone on a Windows drive, the state folder on the distro's own disk:\n%s", w)
	}

	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.No; return i })
	asked = 0
	if w := doctorWarnings(p); strings.Contains(w, "Windows drive") || asked != 0 {
		t.Errorf("off WSL: asked %d times, warnings:\n%s", asked, w)
	}
}

// Doctor hands on the service manager's answer under WSL: one that is off is warned of
// with the fix, and one that could not be asked is unread, never "systemd is off" (R9).
//
// What it costs when this fails: a person is told to edit a file as root
// for a thing nobody could ask, or hears nothing of a systemd that is off.
func TestDoctorSaysWhetherSystemdRunsUnderWSL(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and the machine reader
	p := newProject(t, twoAgentsOnTmux())
	was := MachineInfo
	swap(t, &MachineInfo, func(s string) machine.Info { i := was(s); i.WSL = spec.Yes; return i })
	swap(t, &HostVolume, func(string) spec.VolumeReading { return spec.VolumeReading{Local: spec.Yes, Type: "ext4"} })
	swap(t, &HostManager, func(context.Context) spec.ManagerReading { return spec.ManagerReading{Why: "permission denied"} })
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if u := strings.Join(r.Unread, "\n"); !strings.Contains(u, "whether systemd runs could not be read: permission denied") {
		t.Errorf("unread:\n%s", u)
	}
	if w := strings.Join(r.Warnings, "\n"); strings.Contains(w, "the Engine's user unit cannot be installed") {
		t.Errorf("a systemd nobody could ask was called off:\n%s", w)
	}

	swap(t, &HostManager, func(context.Context) spec.ManagerReading { return spec.ManagerReading{System: spec.No} })
	if w := doctorWarnings(p); !strings.Contains(w, "the Engine's user unit cannot be installed") || !strings.Contains(w, "wsl.exe --shutdown") {
		t.Errorf("a systemd that is off:\n%s", w)
	}
}

func twoAgentsOnTmux() string { return strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1) }
