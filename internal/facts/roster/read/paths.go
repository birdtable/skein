package read

// The roster repo's own files beside skein.toml: the folders a kind's and an
// agent's files are in, and the instruction file each level may keep beside
// its TOML.

// The folders beside skein.toml: kinds/<kind>.toml and agents/<name>.toml,
// each with its .md.
const (
	KindsDir  = "kinds"
	AgentsDir = "agents"
)

// ProjectMD is skein.toml's instruction file, beside it.
const ProjectMD = "skein.md"

// The two file types a roster's folders hold. Anything else there is not
// skein's.
const (
	extTOML = ".toml"
	extMD   = ".md"
)

// Paths name a project's files for Project.
type Paths struct {
	// Roster is skein.toml. Its folder holds skein.md, kinds/ and agents/.
	Roster string
	// Source is the roster as a plan would write it, read in place of the
	// file at Roster, which names it: nil reads the file (team, remove).
	Source []byte
}
