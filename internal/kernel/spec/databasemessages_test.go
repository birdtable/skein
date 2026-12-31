package spec_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A message this side does not speak is refused by name with both versions.
//
// What it costs when this fails: an Engine and a database of two releases
// misread each other, or refuse without saying which of the two is older.
func TestAnUnknownDatabaseMessageIsRefusedWithBothVersions(t *testing.T) {
	t.Parallel()
	for _, name := range append(spec.DatabaseReads(), spec.DatabaseWrites()...) {
		if err := spec.KnownDatabaseMessage(name, 7); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := spec.KnownDatabaseMessage("Forecast", 7)
	if err == nil {
		t.Fatal("an unknown name was accepted")
	}
	for _, want := range []string{`"Forecast"`, "version 7", fmt.Sprintf("version %d", spec.DatabaseMessagesVersion)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not say %s", err, want)
		}
	}
}
