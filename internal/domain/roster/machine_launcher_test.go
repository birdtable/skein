package roster_test

import (
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
)

// machine.toml may name each launcher a roster may, and ssh, which is not one
// of this machine's.
//
// What it costs when this fails: a launcher the roster takes is refused in
// machine.toml, or ssh, which starts nothing, takes the roster's place.
func TestMachineTomlNamesEachLauncherARosterMay(t *testing.T) {
	t.Parallel()
	for _, name := range roster.Launchers() {
		c, err := rostertree.ParseMachine("machine.toml", []byte("[launcher]\nkind = \""+name+"\"\n"))
		if err != nil || c.MachineLauncher() != name {
			t.Errorf("kind = %q names %q: %v", name, c.MachineLauncher(), err)
		}
	}
	for _, body := range []string{"", "[launcher]\nkind = \"ssh\"\nhost = \"box\"\n"} {
		if c, err := rostertree.ParseMachine("machine.toml", []byte(body)); err != nil || c.MachineLauncher() != "" {
			t.Errorf("%q names %q over the roster's: %v", body, c.MachineLauncher(), err)
		}
	}
}
