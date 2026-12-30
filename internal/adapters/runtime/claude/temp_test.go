package claude

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A temp folder TempEnv refuses stops the start, and no folder means
// no variable.
//
// What it costs when this fails: an agent starts with its temp files in the
// shared folder and nothing says so.
func TestATempFolderThatCannotBeSetIsSaid(t *testing.T) {
	t.Parallel()
	s := spec.StartSpec{Project: "acme", Agent: "hub", SessionID: "00000000-0000-4000-8000-000000000001", Tmp: "relative/tmp"}
	if _, err := (&Claude{}).Start(s); !errors.Is(err, proc.ErrTempEnv) {
		t.Errorf("a relative temp folder: %v", err)
	}
	s.Tmp = ""
	c, err := (&Claude{}).Start(s)
	if err != nil {
		t.Fatal(err)
	}
	vars, err := proc.TempEnv(isolate.TempDir(t))
	if err != nil || len(vars) == 0 {
		t.Fatalf("the names a program reads its temp folder by: %q, %v", vars, err)
	}
	for _, kv := range vars {
		k, _, _ := strings.Cut(kv, "=")
		if v, ok := c.Env[k]; ok {
			t.Errorf("no temp folder, yet %s=%q", k, v)
		}
	}
}
