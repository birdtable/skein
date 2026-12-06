package words

import (
	"slices"
	"testing"
)

// A tombstone is a ledger line, and its why is one of three codes: an
// unlisted why, or text, is refused before it is written.
//
// What it costs when this fails: a feeder stores a sentence as a
// tombstone's why, or a tombstone's line is refused as an unknown kind.
func TestTombstoneWords(t *testing.T) {
	t.Parallel()
	if !KindOK(LedgerTombstone) {
		t.Errorf("%q is not a ledger kind", LedgerTombstone)
	}
	if !slices.ContainsFunc(LedgerKinds, func(k LedgerKind) bool { return k.Kind == LedgerTombstone }) {
		t.Errorf("LedgerKinds does not list %q", LedgerTombstone)
	}
	for _, code := range []string{"erasure_request", "retention", "class_change"} {
		w, err := ParseTombstoneWhy(code)
		if err != nil || string(w) != code {
			t.Errorf("ParseTombstoneWhy(%q) = %q, %v; want the code", code, w, err)
		}
	}
	if len(TombstoneWhys()) != 3 {
		t.Errorf("TombstoneWhys = %v, want the three codes", TombstoneWhys())
	}
	for _, bad := range []string{"", "Retention", "a person asked", "acme.retention"} {
		if w, err := ParseTombstoneWhy(bad); err == nil {
			t.Errorf("ParseTombstoneWhy(%q) = %q, want it refused", bad, w)
		}
	}
}
