package spec

// The Template slot: a project's starting files, fetched from a folder or
// a repo, checked against their digest, and compared with what a project holds. The core
// compiles without a filler. Interface only: no adapter.

// A Folder is a fetched template: where it was staged, its digest and the commit it came
// from, "" for a plain folder.
type Folder struct {
	Path   string
	Digest string
	Commit string
}

// A Drift is one file where a project's copy differs from the template's current folder.
type Drift struct {
	Path string
	Want string // the template's digest, "" where the template has no such file
	Have string // the copy's digest, "" where the copy has none
}

// A Template fetches, verifies and compares templates.
type Template interface {
	// Fetch stages the template name at version and returns where it is.
	Fetch(name, version string) (Folder, error)
	// Verify checks the folder against digest; a mismatch is an error.
	Verify(f Folder, digest string) error
	// Diff lists where copied, the project's copy, differs from current, the template's.
	Diff(copied, current Folder) ([]Drift, error)
}
