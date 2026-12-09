package machine

// Whether the machine runs under WSL (ruling 23): Windows runs
// agents through WSL, as Linux, but its files under /mnt behave as
// Windows' do, so doctor needs to know. go-proc's kernel.WSL reads it from
// the running kernel's release and version, which Microsoft builds every WSL
// kernel to name; nothing is guessed from the environment. A kernel that
// can't be read is unread, never "not WSL" (R5).

import (
	"github.com/birdtable/go-proc/kernel"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// wslFrom is whether the machine runs under WSL, as read says, and why when
// it is unread.
func wslFrom(read func() (bool, error)) (spec.Tri, string) {
	wsl, err := read()
	switch {
	case err != nil:
		return spec.Unread, "WSL: " + err.Error()
	case wsl:
		return spec.Yes, ""
	}
	return spec.No, ""
}

// readWSL fills i.WSL from go-proc's reading of the kernel.
func readWSL(i *Info) {
	w, why := wslFrom(kernel.WSL)
	i.WSL = w
	if why != "" {
		i.Unread = append(i.Unread, why)
	}
}
