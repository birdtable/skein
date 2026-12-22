package spec

import "sync"

// A SameFolder is whether two paths, links followed, that are spelled apart
// name one folder, as the file system holds them: in another letter case on
// one that ignores case, or by the short name (8.3) Windows keeps beside a
// long one. One it can't look at is Unread, never No (R5).
// internal/adapters/dirs fills the slot. The domain asks it only of paths
// that may be one, and settles every other by their text.
type SameFolder func(a, b string) Tri

// The build's answer is wired as its process table is: cmd/skein's init
// registers it, one file per adapter (X-193).
var (
	sameFolderMu sync.Mutex //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
	sameFolder   SameFolder //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
)

// RegisterSameFolder wires f as the build's answer and returns a function
// that puts back what was wired before, for a test's cleanup. A build wires
// once.
func RegisterSameFolder(f SameFolder) (restore func()) {
	sameFolderMu.Lock()
	defer sameFolderMu.Unlock()
	prev := sameFolder
	sameFolder = f
	return func() {
		sameFolderMu.Lock()
		defer sameFolderMu.Unlock()
		sameFolder = prev
	}
}

// WiredSameFolder is the answer the build wired, nil for none, which the
// domain reads as unread.
func WiredSameFolder() SameFolder {
	sameFolderMu.Lock()
	defer sameFolderMu.Unlock()
	return sameFolder
}
