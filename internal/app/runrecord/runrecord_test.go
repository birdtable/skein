package runrecord

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec/fake"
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
	kept := &fake.RunRecords{}
	j := Open(kept, []string{"skein", "stop", "builder-2", "--apply", "--note=" + token})
	j.Change("close builder-2  " + token)
	if err := j.Finish(0, "done", "builder-2 stood down"); err != nil {
		t.Fatal(err)
	}
	runs := kept.Runs
	if len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	argv, changes := strings.Join(runs[0].Argv, " "), strings.Join(runs[0].Changes, " ")
	const mark = "[redacted: github-app-token]"
	if strings.Contains(argv+changes, token) || !strings.Contains(argv, mark) || !strings.Contains(changes, mark) {
		t.Errorf("argv %q, changes %q: want the token masked as %s in both", argv, changes, mark)
	}
}

// A run that changes nothing begins no record; one whose record cannot be
// begun asks once, keeps going and says why at its end.
//
// What it costs when this fails: every dry run leaves a record, or a run
// ends as if its record had been kept.
func TestARunRecordThatCannotBeBegunIsSaidAtTheEnd(t *testing.T) {
	t.Parallel()
	quiet := &fake.RunRecords{}
	if err := Open(quiet, []string{"skein", "up"}).Finish(0, "done", ""); err != nil || len(quiet.Runs) != 0 {
		t.Errorf("a run that changed nothing: %d runs, %v", len(quiet.Runs), err)
	}
	down := errors.New("down")
	kept := &fake.RunRecords{Err: down}
	j := Open(kept, []string{"skein", "up", "--apply"})
	j.Change("start builder-1")
	kept.Err = nil
	j.Change("start builder-2")
	if err := j.Finish(0, "done", ""); !errors.Is(err, down) || len(kept.Runs) != 0 {
		t.Errorf("a record that could not be begun: %d runs, %v", len(kept.Runs), err)
	}
}
