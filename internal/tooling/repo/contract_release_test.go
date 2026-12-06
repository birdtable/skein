package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// contractPin is the hook contract the last release shipped (#215, G-513): a release whose
// contract differs from it says so in its notes, and the release moves the pin.
const contractPin = ".changes/hook-contract"

// contractWords are the words a release's notes say a contract change in.
const contractWords = "hook contract"

// contractNamed refuses notes for the release next that do not say a change of the hook
// contract from pin, the last release's, to contract, this tree's: a host's plugin of the
// old contract is refused by this skein, so the person installing it must read why. notes
// are the release's change files by name; a release of the pinned contract needs no words.
func contractNamed(pin, contract int, next string, notes map[string]string) error {
	if pin == contract {
		return nil
	}
	for _, n := range notes {
		if strings.Contains(strings.ToLower(n), contractWords) {
			return nil
		}
	}
	return fmt.Errorf("%s moves the hook contract from %d (%s) to %d (spec.ContractVersion), and none of its %d change files says %q: "+
		"write one that says the hook contract is now %d and a host needs this release's plugin", next, pin, contractPin, contract, len(notes), contractWords, contract)
}

// The next release names a change of the hook contract in its notes: with the pin at the last
// release's contract and this tree's spec.ContractVersion, the change files under
// .changes/unreleased say "hook contract" whenever the two differ. A release, patch or minor,
// that changes the contract and says nothing is refused; one that changes nothing needs no words.
//
// What it costs when this fails: a release changes what the hooks read, every host on the old
// plugin is refused at its next start, and nothing the person read said why.
func TestReleaseNamesContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		pin, contract int
		next          string
		notes         map[string]string
		red           bool
	}{
		{"no change, no words", 2, 2, "v0.4.0", map[string]string{"a.yaml": "body: A feature."}, false},
		{"a change, said", 2, 3, "v0.4.0", map[string]string{"a.yaml": "body: A feature.", "b.yaml": "body: The Hook Contract is now 3."}, false},
		{"a change, missed", 2, 3, "v0.4.0", map[string]string{"a.yaml": "body: A feature."}, true},
		{"a change in a patch, missed", 2, 3, "v0.3.1", map[string]string{"a.yaml": "body: A fix."}, true},
		{"a change with no change file", 2, 3, "v0.3.1", nil, true},
	} {
		err := contractNamed(tc.pin, tc.contract, tc.next, tc.notes)
		if (err != nil) != tc.red || (err != nil && (!strings.Contains(err.Error(), "from 2") || !strings.Contains(err.Error(), "to 3"))) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}

	r := root(t)
	b, err := os.ReadFile(filepath.Join(r, contractPin))
	if err != nil {
		t.Fatal(err)
	}
	pin, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pin < 1 || pin > spec.ContractVersion {
		t.Fatalf("%s holds %q: the contract the last release shipped, a number no higher than spec.ContractVersion %d (%v)", contractPin, b, spec.ContractVersion, err)
	}
	files, err := filepath.Glob(filepath.Join(r, ".changes", "unreleased", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		notes[filepath.Base(f)] = string(b)
	}
	if err := contractNamed(pin, spec.ContractVersion, "the next release", notes); err != nil {
		t.Error(err)
	}
}
