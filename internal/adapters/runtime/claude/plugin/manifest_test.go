package plugin

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A plugin built for this skein's hook contract passes; one built for another, behind or ahead,
// is refused naming both numbers; a manifest that names none, or names something else, is
// refused as it is. The manifest skein writes today carries the binary's own contract.
//
// What it costs when this fails: a host one contract version behind runs hooks that read a
// brief and events they were not built for, and nothing says why the agents there misbehave.
func TestManifestContract(t *testing.T) {
	t.Parallel()
	files, err := claude.Plugin{}.PluginFiles(hook.Plugin("/usr/local/bin/skein"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(files[".claude-plugin/plugin.json"], spec.ContractVersion); err != nil {
		t.Errorf("the manifest skein writes: %v", err)
	}
	m := func(c string) []byte {
		return []byte(`{"name": "skein", "description": "d", "hookContract": ` + c + `}`)
	}
	for _, tc := range []struct {
		name   string
		plugin int
	}{{"one behind", spec.ContractVersion - 1}, {"one ahead", spec.ContractVersion + 1}} {
		err := Check(m(strconv.Itoa(tc.plugin)), spec.ContractVersion)
		var mm *MismatchError
		if !errors.As(err, &mm) || mm.Plugin != tc.plugin || mm.Skein != spec.ContractVersion ||
			!strings.Contains(err.Error(), "hook contract "+strconv.Itoa(tc.plugin)) || !strings.Contains(err.Error(), "for "+strconv.Itoa(spec.ContractVersion)) {
			t.Errorf("%s: a plugin of contract %d under skein's %d: %v", tc.name, tc.plugin, spec.ContractVersion, err)
		}
	}
	if err := Check(m(strconv.Itoa(spec.ContractVersion)), spec.ContractVersion); err != nil {
		t.Errorf("a matching plugin: %v", err)
	}
	if err := Check([]byte(`{"name": "skein", "description": "d"}`), spec.ContractVersion); !errors.Is(err, ErrNoContract) {
		t.Errorf("a manifest of no contract: %v", err)
	}
	for _, bad := range []string{`"2"`, `2.5`, `0`, `-1`} {
		if err := Check(m(bad), spec.ContractVersion); err == nil || errors.As(err, new(*MismatchError)) {
			t.Errorf("hookContract %s: %v", bad, err)
		}
	}
	if err := Check([]byte(`{`), spec.ContractVersion); err == nil {
		t.Error("a manifest that is not JSON was taken")
	}
}
