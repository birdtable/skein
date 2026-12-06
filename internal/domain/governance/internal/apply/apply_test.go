package apply

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/domain/governance/contract"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// Each class stores a value as it says.
// Full keeps the bytes; redacted removes a planted token; hash is the same
// under one salt and different under another, and is not the value's own
// sha256; pointer keeps the reference and no byte of the value; a class
// that is none of the four is refused.
//
// What it costs when this fails: a hash-tagged field is a bare digest a
// dictionary reverses, a redacted one keeps a live token in the record, or
// a pointer-tagged one keeps the content it was meant to leave out.
func TestApplyClass(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	value := []byte("clone with " + token + " now")
	salt, other := []byte("salt-one"), []byte("salt-two")

	if got, err := Apply(contract.Full, value, salt, "ref"); err != nil || got != string(value) {
		t.Errorf("full: %q %v", got, err)
	}

	got, err := Apply(contract.Redacted, value, salt, "ref")
	if err != nil || strings.Contains(got, token) || !strings.Contains(got, "[redacted: github-pat]") {
		t.Errorf("redacted kept the token or lost the text: %q %v", got, err)
	}

	h1, _ := Apply(contract.Hash, value, salt, "ref")
	h2, _ := Apply(contract.Hash, value, salt, "ref")
	h3, _ := Apply(contract.Hash, value, other, "ref")
	h4, _ := Apply(contract.Hash, []byte("x"), salt, "ref")
	if h1 != h2 {
		t.Errorf("the same value and salt gave two digests: %s %s", h1, h2)
	}
	if h1 == h3 {
		t.Errorf("a different salt gave the same digest: %s", h1)
	}
	if h1 == h4 || len(h1) != 64 {
		t.Errorf("digest %q (%d) for another value matched or is not sha256 hex", h1, len(h1))
	}
	if strings.Contains(h1, token) {
		t.Error("the digest holds the value")
	}
	if bare := sha256.Sum256(value); h1 == hex.EncodeToString(bare[:]) {
		t.Error("the digest is the unsalted sha256 of the value")
	}

	p, err := Apply(contract.Pointer, value, salt, "blob:7")
	if err != nil || p != "blob:7" || strings.Contains(p, "clone") {
		t.Errorf("pointer: %q %v", p, err)
	}

	for _, c := range []contract.Class{0, 9} {
		if _, err := Apply(c, value, salt, "ref"); err == nil {
			t.Errorf("class %d was applied", c)
		}
	}
}
