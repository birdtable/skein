package gitread

import (
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// gitFake is the stand-in git with the steps these tests add.
const gitFake = "github.com/birdtable/skein/internal/adapters/gitread/testdata/gitfake"

// testBudget is how long a short read may take in these tests: a read that
// ran past DefaultTimeout at a load of 19 measured the machine, not the code.
const testBudget = 2 * time.Minute

func TestMain(m *testing.M) {
	SetTimeout(testBudget)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The short reads take the budget the test setter gives them: with a budget
// of a nanosecond the same read is cut off, and with the tests' own it
// reads. So the flake was the three seconds, and the setter is what lifts it.
//
// What it costs when this fails: a test of a short read fails at a load of
// 19 on a three-second wall clock, and the failure says nothing of the code.
func TestTheShortReadsTakeTheTestsBudget(t *testing.T) {
	if got := ShortTimeout(); got != testBudget {
		t.Fatalf("the short reads are bounded by %s in a test, want %s", got, testBudget)
	}
	root := t.TempDir()
	origin := root + "/origin.git"
	seed := root + "/seed"
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(seed+"/a.txt", []byte("a\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")

	defer SetTimeout(testBudget)
	SetTimeout(time.Nanosecond)
	if _, err := Root(t.Context(), seed); err == nil {
		t.Error("a read under a budget of a nanosecond was not cut off")
	}
	SetTimeout(testBudget)
	if _, err := Root(t.Context(), seed); err != nil {
		t.Errorf("a read under the tests' budget failed: %v", err)
	}
}
