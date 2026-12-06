package repo

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #3466: skein takes the Charm family at go-console's versions and bumps none
// by hand: for every charm.land or github.com/charmbracelet module go-console's
// go.mod requires directly, the version this build selects is the one it
// requires. The floor is read from go-console's go.mod in the module cache,
// so it moves with each go-console release and the test holds no numbers.
//
// What it costs when this fails: skein links a lipgloss or bubbletea go-console
// was never built or tested against, and its goldens no longer guard the
// painting.
func TestCharmAtGoConsolesVersions(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	out, err := goCommand(root, "list", "-m", "-f", "{{.Path}} {{.Version}} {{.GoMod}}", "all")
	if err != nil {
		t.Fatal(err)
	}
	selected, console := map[string]string{}, ""
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		selected[f[0]] = f[1]
		if f[0] == "github.com/birdtable/go-console" && len(f) == 3 {
			console = f[2]
		}
	}
	if console == "" {
		t.Fatal("go list -m names no go-console go.mod: skein takes the Charm family through go-console")
	}
	mod, err := goCommand(root, "mod", "edit", "-json", console)
	if err != nil {
		t.Fatal(err)
	}
	floor, err := charmFloor(mod)
	if err != nil {
		t.Fatalf("go-console's go.mod %s: %v", console, err)
	}
	if len(floor) == 0 {
		t.Fatalf("go-console's go.mod %s requires no Charm module, so this reads no floor", console)
	}
	for _, d := range charmDrift(selected, floor) {
		t.Error(d)
	}
}

// charmFloor is every Charm module a go.mod, as go mod edit -json prints it,
// requires directly, with its version.
func charmFloor(modJSON []byte) (map[string]string, error) {
	var m struct {
		Require []struct {
			Path, Version string
			Indirect      bool
		}
	}
	if err := json.Unmarshal(modJSON, &m); err != nil {
		return nil, err
	}
	floor := map[string]string{}
	for _, r := range m.Require {
		if !r.Indirect && (strings.HasPrefix(r.Path, "charm.land/") || strings.HasPrefix(r.Path, "github.com/charmbracelet/")) {
			floor[r.Path] = r.Version
		}
	}
	return floor, nil
}

// charmDrift is what differs between the versions selected and the floor, a
// line per module, sorted.
func charmDrift(selected, floor map[string]string) []string {
	var out []string
	for path, want := range floor {
		if got, ok := selected[path]; ok && got != want {
			out = append(out, path+" is at "+got+", and go-console requires "+want+": skein takes the Charm family at go-console's versions and bumps none by hand (#3466)")
		}
	}
	slices.Sort(out)
	return out
}
