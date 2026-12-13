package cmd

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// nowFleet is a roster of n agents in one repo whose NOW lines go to one
// run log, as a live fleet's seats write theirs.
func nowFleet(n int) string {
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 30\n\n[runs]\nrepo = \"acme/hq\"\n\n")
	for i := range n {
		fmt.Fprintf(&b, "[[agent]]\nname = \"builder-%d\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"builder-%d\"\n\n", i, i)
	}
	return b.String()
}

// aged sets every file and folder under each of roots an hour back, as a
// roster nobody has edited for a while reads: a file written in the last
// moments is one a kept tree is never trusted over.
func aged(tb testing.TB, roots ...string) {
	tb.Helper()
	then := time.Now().Add(-time.Hour)
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return os.Chtimes(p, then, then)
		})
		if err != nil {
			tb.Fatal(err)
		}
	}
}

// quiet sends what the commands print nowhere for tb, as the worker's
// answers go back over the door and not to a terminal.
func quiet(tb testing.TB) {
	tb.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		tb.Fatal(err)
	}
	so, se := os.Stdout, os.Stderr    //nolint:forbidigo // the process's streams, which the benchmark puts back, as capture does
	os.Stdout, os.Stderr = null, null //nolint:forbidigo // what the commands print goes nowhere for the run
	tb.Cleanup(func() {
		os.Stdout, os.Stderr = so, se //nolint:forbidigo // the process's streams put back
		_ = null.Close()
	})
}

// BenchmarkAHundredNowLines is 100 `skein log now` commands served by the
// Engine's worker over a fleet of 17 agents, each seat's line in turn, as
// doCommand runs each one the door hands on: the fleet opened for each, the
// line written through a fake forge. Its allocations are what drives the
// worker's GC; run with -memprofile to see where they come from.
func BenchmarkAHundredNowLines(b *testing.B) {
	const seats, lines = 17, 100
	p := newProject(b, nowFleet(seats))
	dryRun(b, false)
	aged(b, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"))
	swap(b, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	var f *runlog.FakeForge
	swap(b, &logNowForge, func() spec.Forge { return f })
	quiet(b)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		f = &runlog.FakeForge{}
		for i := range lines {
			who, text := fmt.Sprintf("builder-%d", i%seats), fmt.Sprintf("line %d", i)
			got := doCommand(ctx, p.file, spec.EngineCommand{Fleet: "acme", Command: logNowCommand, Caller: who,
				Plan: nowline.Digest(who, text), Args: map[string]string{argText: text}})
			if got.Code != 0 {
				b.Fatalf("line %d by %s: %+v", i, who, got)
			}
		}
	}
}
