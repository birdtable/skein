package hooks

import (
	"strings"
	"testing"
)

// The rules a roster clears by are compiled once while it reads the same, and
// a changed roster's are its own at the next call, one that can't be read
// included.
//
// What it costs when this fails: each finished tool call compiles every
// pattern again, or a pattern a person just added clears nothing until the
// Engine restarts.
func TestTheRedactionIsKeptWhileTheRosterStands(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics under a parallel test
	with := func(expr string) []byte {
		return []byte("fleet = \"acme\"\n\n[rules.redact]\ntools = [\"Bash\"]\npatterns = [{ name = \"acme-token\", expr = \"" + expr + "\" }]\n")
	}
	of := func(source []byte) (Redaction, error) { return redactionOf("kept/skein.toml", source) }
	cleared := func(source []byte, text string) bool {
		t.Helper()
		r, err := of(source)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(r.Set.String(text), "[redacted: acme-token]")
	}

	first := with("acme_[0-9]+")
	if !cleared(first, "acme_12") {
		t.Fatal("the roster's own pattern cleared nothing")
	}
	again := with("acme_[0-9]+") // the same bytes, read again
	if n := testing.AllocsPerRun(10, func() { _, _ = of(again) }); n > 5 {
		t.Errorf("a roster that reads the same made %.0f allocations a call: its patterns are compiled again", n)
	}

	changed := with("tidy_[0-9]+")
	if cleared(changed, "acme_12") || !cleared(changed, "tidy_12") {
		t.Error("a changed roster is cleared by the pattern it had before")
	}
	if _, err := of(with("tidy_[0-9")); err == nil {
		t.Error("a pattern that does not compile gave the rules the roster had before, and no error")
	}
	if !cleared(first, "acme_12") {
		t.Error("the roster put back as it was does not clear by its own pattern")
	}
}
