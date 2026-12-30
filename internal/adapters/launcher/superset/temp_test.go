package superset

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The agent's own temp folder reaches this launcher's child under
// every name a program reads it by.
//
// What it costs when this fails: a program that reads TMP or TEMP writes to
// the machine's shared temp folder, which nobody counts or prunes.
func TestAnAgentsTempFolderReachesTheLaunch(t *testing.T) {
	t.Parallel()
	tmp := filepath.Join(isolate.TempDir(t), "hub", "tmp") // absolute on every system, which a temp folder must be
	c, err := (&claude.Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "hub", SessionID: "00000000-0000-4000-8000-000000000001", Tmp: tmp})
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&Launcher{Env: func(string) string { return "" }}).line(t.Context(), c, "")
	if err != nil {
		t.Fatal(err)
	}
	vars, err := proc.TempEnv(tmp)
	if err != nil || len(vars) == 0 {
		t.Fatalf("the names a program reads its temp folder by: %q, %v", vars, err)
	}
	for _, want := range vars {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in:\n%s", want, got)
		}
	}
}
