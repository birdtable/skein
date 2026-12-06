package read

// machine.toml's [guards] keys for a scratch folder: the size past which
// doctor reports an agent's scratch folder (G-491). The disk is the
// operator's to size, so it is a machine key, not a constant, and
// G-491's numbers set its defaults: 2 GiB, or 200,000 files. A value below
// 1 is refused with its line; a key [guards] does not hold is named with
// the nearest it does, account and account_reserve among them, which the
// machine reader takes.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The [guards] keys: the two this reader takes, and the account guard's,
// which internal/machine takes.
const (
	KeyScratchWarnBytes = "scratch_warn_bytes"
	KeyScratchWarnFiles = "scratch_warn_files"
	keyAccount          = "account"
	keyAccountReserve   = "account_reserve"
	guardsTable         = "guards"
)

// GuardKeys are the keys machine.toml's [guards] may hold; any other is a
// finding.
func GuardKeys() []string {
	return []string{keyAccount, keyAccountReserve, KeyScratchWarnBytes, KeyScratchWarnFiles}
}

// The defaults, G-491's: warn at 2 GiB or 200,000 files.
const (
	DefaultScratchWarnBytes int64 = 2 << 30
	DefaultScratchWarnFiles int64 = 200_000
)

// MachineGuards are the scratch limits machine.toml's [guards] sets, each
// its default where the file leaves it out, and where each was written, the
// zero Source for a default.
type MachineGuards struct {
	ScratchWarnBytes, ScratchWarnFiles int64
	BytesAt, FilesAt                   Source
}

// MachineGuardsOf reads src, machine.toml shown as show. A file TOML cannot
// parse is an error naming its line; a value of the wrong shape, or below
// 1, is a finding with its line and the default stands; a key [guards] does
// not hold is a finding naming the nearest key it does.
func MachineGuardsOf(show string, src []byte) (MachineGuards, []Finding, error) {
	g := MachineGuards{ScratchWarnBytes: DefaultScratchWarnBytes, ScratchWarnFiles: DefaultScratchWarnFiles}
	m, err := Tree(show, src)
	if err != nil {
		return g, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: "machine", File: show, Line: lineOf(lines, path)} }
	raw, ok := m[guardsTable]
	if !ok {
		return g, nil, nil
	}
	t, ok := raw.(map[string]any)
	if !ok {
		return g, []Finding{{At: at(guardsTable), Key: guardsTable, Text: "guards is a table: [guards]"}}, nil
	}
	var finds []Finding
	for _, k := range slices.Sorted(maps.Keys(t)) {
		path := guardsTable + "." + k
		switch k {
		case KeyScratchWarnBytes, KeyScratchWarnFiles:
			n, isInt := t[k].(int64)
			if !isInt || n < 1 {
				finds = append(finds, Finding{At: at(path), Key: k, Text: fmt.Sprintf("%s: %v is no limit: a count, 1 or more", path, t[k])})
				continue
			}
			if k == KeyScratchWarnBytes {
				g.ScratchWarnBytes, g.BytesAt = n, at(path)
			} else {
				g.ScratchWarnFiles, g.FilesAt = n, at(path)
			}
		case keyAccount, keyAccountReserve:
			// the machine reader's (internal/machine)
		default:
			why := fmt.Sprintf("guards holds no key %s; its keys are %s", k, strings.Join(GuardKeys(), ", "))
			if near := nearest.Name(k, GuardKeys()); near != "" {
				why += fmt.Sprintf(". Did you mean %s?", near)
			}
			finds = append(finds, Finding{At: at(path), Key: k, Text: why})
		}
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return g, finds, nil
}
