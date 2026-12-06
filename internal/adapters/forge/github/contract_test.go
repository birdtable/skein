package github

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// gh keeps the Forge slot's promises when it cannot reach GitHub: the fake
// gh with nothing to print fails every call, and every answer is an error
// (#872).
//
// What it costs when this fails: a forge that is down reads as a pull
// request with no reviews and a branch that requires none.
func TestGhKeepsTheForgeContract(t *testing.T) {
	contract.Forge(t, func(t *testing.T) contract.ForgeCase {
		fake := standin.Place(t, t.TempDir(), "gh")
		t.Setenv("SKEIN_GH", fake)
		t.Setenv("SKEIN_FAKE_GH_STATE", "")
		clear(cache)
		return contract.ForgeCase{Forge: Reader{}, Repo: "acme/shop", Branch: "main", Ticket: "acme/shop#62", PR: "acme/shop#63"}
	})
}
