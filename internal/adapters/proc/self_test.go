package proc

import (
	"slices"
	"testing"
	"time"
)

// skein's own command, run for the app, is handed its arguments as they are
// and lets what it starts outlive it.
//
// What it costs when this fails: a session the app started on Windows dies as
// the command that started it ends.
func TestSkeinsOwnCommandLetsWhatItStartsOutliveIt(t *testing.T) {
	t.Parallel()
	args := []string{"start", "builder-2", "--apply"}
	c := selfCmd("C:/skein/skein.exe", args, time.Minute)
	if !c.AllowBreakaway {
		t.Error("the run lets nothing leave its job: a session it starts ends with it")
	}
	if c.Path != "C:/skein/skein.exe" || !slices.Equal(c.Args, args) || c.Timeout != time.Minute || c.Stdin != nil {
		t.Errorf("the run is not the command it was handed: %+v", c)
	}
}
