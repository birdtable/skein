package roster

import (
	"os"

	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// parseMachine is machine.toml's bytes made a Machine, as
// rostertree.ParseMachine makes them.
func parseMachine(path string, b []byte) (Machine, error) {
	doc, err := tomllines.Doc(path, LevelMachine.String(), b)
	if err != nil {
		return Machine{}, err
	}
	return BuildMachine(doc)
}

// readMachine is parseMachine of the file a case wrote at path.
func readMachine(path string) (Machine, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Machine{}, err
	}
	return parseMachine(path, b)
}
