package guard

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard/contract"
)

// The setup check, last in the order, holds a start whose agent's last
// setup run failed, naming why; refuses one whose record can't be read,
// as every check does; and passes one with no failed run.
//
// What it costs when this fails: an agent starts again on a worktree whose
// install failed and works on a broken tree, or a record nobody read
// passes as clean.
func TestASetupThatFailedHoldsTheNextStart(t *testing.T) {
	t.Parallel()
	s := contract.Start{Project: "acme", Agent: "builder-2"}
	for name, c := range map[string]struct {
		failed  func(project, agent string) (string, error)
		refused bool
		says    string
	}{
		"failed": {func(p, a string) (string, error) {
			return "make deps ended 2 in skein job build, run build@x, in /w", nil
		}, true, "setup failed: make deps ended 2 in skein job build, run build@x"},
		"unread":     {func(string, string) (string, error) { return "", errors.New("permission denied") }, true, "builder-2's setup record: permission denied"},
		"clean":      {func(string, string) (string, error) { return "", nil }, false, "no failed setup step"},
		"none wired": {nil, false, "no setup step is read"},
	} {
		v := Setup{Failed: c.failed}.Check(context.Background(), s)
		if v.Refused != c.refused || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	if Order[len(Order)-1] != NameSetup {
		t.Errorf("the setup check is not last: %v", Order)
	}
}
