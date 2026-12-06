package spec_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A-18. A minted session id is the standard library's UUID, version 4, in
// the lowercase 8-4-4-4-12 form Claude's --session-id takes and skein stored
// before: it parses back to itself, its version nibble is 4 and its variant
// RFC 9562's, and no two are the same.
//
// What it costs when this fails: claude refuses the id a start hands it, or
// two agents resume one conversation.
func TestASessionIDIsAVersion4UUID(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 100 {
		id, err := spec.NewSessionID()
		if err != nil {
			t.Fatal(err)
		}
		u, err := uuid.Parse(id)
		switch {
		case err != nil || u.String() != id:
			t.Fatalf("%q does not parse back to itself: %v", id, err)
		case len(id) != 36 || id[14] != '4' || !strings.ContainsRune("89ab", rune(id[19])):
			t.Fatalf("%q is not a version 4 UUID of RFC 9562's variant", id)
		case seen[id]:
			t.Fatalf("%q minted twice", id)
		}
		seen[id] = true
	}
}
