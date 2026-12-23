package roster

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// Every value machine.toml's checks refuse is told at its key's line, the
// file's first first; one whose key the file does not hold has its table's
// line, and one that names no key has the file alone.
//
// What it costs when this fails: a refused machine.toml holds every start on
// the machine, and a person looks through the whole file for the one line.
func TestARefusedMachineValueIsToldAtItsLine(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"cap = 4\n[store]\nkeep_days = -1\n":                                   "machine.toml:3: store.keep_days is -1: a day or more is kept, or 0 for good",
		"[store]\nkeep_days = -1\n[disk]\nscratch_days = 0\n":                  "machine.toml:2: store.keep_days is -1: a day or more is kept, or 0 for good\nmachine.toml:4: disk.scratch_days is 0, and scratch is kept at least 1 day",
		"[store]\nmax_size = \"lots\"\n":                                       "machine.toml:2: store.max_size: \"lots\" is not a size like 64G or 512M, or \"unlimited\"",
		"\n[jobs.t]\nslots = 0\ncommands = [\"Bash(x)\"]\n":                    "machine.toml:2: jobs.t: slots is 0, and at least 1 has to run",
		"[jobs.t]\nslots = 1\ncommands = [\"Bash(x)\"]\nstall_after = \"1\"\n": "machine.toml:4: jobs.t.stall_after \"1\" is not a time like 30m",
		"[clones]\n\"acme/x\" = \"here\"\n":                                    "machine.toml:2: clones.\"acme/x\": \"here\" is not a folder's absolute path or one from ~/",
		"[launcher]\nkind = \"none\"\n":                                        "machine.toml:2: launcher.kind \"none\" is not one of ",
		"[skein]\npath = \"here\"\n":                                           "machine.toml:2: skein.path \"here\" is not an absolute path",
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q:\n got %v\nwant %s", body, err, want)
		}
	}
	doc, err := tomllines.Doc("machine.toml", "machine", []byte("[jobs.t]\nslots = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	for said, want := range map[string]string{
		"[jobs] cores: too many": "machine.toml:1: [jobs] cores: too many",
		"nothing here":           "machine.toml: nothing here",
	} {
		if err := atLines(doc, errors.New(said)); err.Error() != want {
			t.Errorf("%q is told as %q, not %q", said, err, want)
		}
	}
}

// Each value the key table takes says, of a value of another kind, the kind
// that is there and the kind expected, with the values where they are few;
// and every kind TOML has is named.
func TestASettingOfTheWrongKindSaysBoth(t *testing.T) {
	t.Parallel()
	given := map[string]any{
		"a string": "x", "an integer": int64(1), "a float": 1.5, "a boolean": true, "a datetime": struct{}{},
		"a list": []any{}, "a table": map[string]any{}, "an array of tables": []map[string]any{},
	}
	takes := map[KeyType]string{TypeString: "a string", TypeInt: "an integer", TypeBool: "a boolean", TypeList: "a list", TypeTable: "a table"}
	for _, k := range Keys() {
		for got, raw := range given {
			if got == takes[k.Type] {
				continue
			}
			_, why := k.Value(raw)
			if head := fmt.Sprintf("is %s here, %s", got, takes[k.Type]); !strings.HasPrefix(why, head) || !strings.Contains(why, " was expected") {
				t.Errorf("%s given %s says %q, want it to begin %q", k.Name, got, why, head)
			}
			for _, v := range k.oneOf {
				if !strings.Contains(why, v) {
					t.Errorf("%s given %s says %q, which leaves out %s", k.Name, got, why, v)
				}
			}
		}
	}
}
