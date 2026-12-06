package machine

// Whether the machine runs under WSL (ruling 23): Windows runs
// agents through WSL, as Linux, but its files under /mnt behave as
// Windows' do, so doctor needs to know. The kernel's own version line
// says it, and Microsoft builds every WSL kernel (WSL1's and WSL2's both
// name it); nothing is guessed from the environment. The line is read
// where the platform's files are (platform_other.go), and a line that
// can't be read is unread, never "not WSL" (R5).

import (
	"bytes"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// wslOf is whether the kernel whose version line is version is WSL's.
func wslOf(version []byte) spec.Tri {
	if bytes.Contains(bytes.ToLower(version), []byte("microsoft")) {
		return spec.Yes
	}
	return spec.No
}

// wslFrom is whether the machine runs under WSL, as read reads the kernel's
// version line, and why when it is unread. read answers none for a machine
// with no Linux kernel at all, which is not WSL.
func wslFrom(read func() (version []byte, none bool, err error)) (spec.Tri, string) {
	version, none, err := read()
	switch {
	case err != nil:
		return spec.Unread, "WSL: " + err.Error()
	case none:
		return spec.No, ""
	}
	return wslOf(version), ""
}

// readWSL fills i.WSL from the kernel's version line.
func readWSL(i *Info) {
	w, why := wslFrom(kernelVersion)
	i.WSL = w
	if why != "" {
		i.Unread = append(i.Unread, why)
	}
}
