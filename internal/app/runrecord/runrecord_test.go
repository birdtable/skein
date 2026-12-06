package runrecord

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-run/runlog"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A-28. What a run typed and each change it printed reach the run log
// through the binary's shapes: a GitHub Action's ghs_ token, which skein's
// own patterns once marked github-pat, is masked under gitleaks' id in both.
//
// What it costs when this fails: a token typed on a command line or printed
// in a change sits in the run log in full.
func TestARunRecordMasksATokenThroughTheShapes(t *testing.T) {
	t.Parallel()
	token := "gh" + "s_" + strings.Repeat("A", 36) // built here, so no scanner finds a token in the source
	j, err := Open(paths.Dirs{State: t.TempDir()}, []string{"skein", "stop", "builder-2", "--apply", "--note=" + token})
	if err != nil {
		t.Fatal(err)
	}
	j.Change("close builder-2  " + token)
	if err := j.Finish(0, "done", "builder-2 stood down"); err != nil {
		t.Fatal(err)
	}
	runs, err := runlog.Log{Path: j.Path()}.Read(context.Background())
	if err != nil || len(runs) != 1 {
		t.Fatalf("%d runs, %v", len(runs), err)
	}
	argv, changes := strings.Join(runs[0].Argv, " "), strings.Join(runs[0].Changes, " ")
	const mark = "[redacted: github-app-token]"
	if strings.Contains(argv+changes, token) || !strings.Contains(argv, mark) || !strings.Contains(changes, mark) {
		t.Errorf("argv %q, changes %q: want the token masked as %s in both", argv, changes, mark)
	}
}
