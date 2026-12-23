package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lineFile is a file holding body, for --body-file.
func lineFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(isolate.TempDir(t), "line.txt")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// logNowDoor is an Engine that takes each Command and says it is done.
func logNowDoor(t *testing.T) *fakeDoor {
	t.Helper()
	door := &fakeDoor{upAt: 1, applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	return door
}

// A line from a file lands in the run log as one given in the command does,
// and neither the command nor the worker says its text: the worker's output
// is the Engine's log.
//
// What it costs when this fails: a line that names a forbidden command is
// refused by a harness's deny rule, or its text is read in a log.
func TestANowLineFromAFileLandsAndIsNotSaid(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, logNowRoster)
	swap(t, &logNowAgent, func() string { return "builder" })
	swap(t, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	f := &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return f })
	const text = "the run of forbidden-thing was refused"
	body := lineFile(t, "\ufeff"+text+"\r\n")

	door := logNowDoor(t)
	dryRun(t, true)
	out, code := capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, BodyFile: body}) })
	if code != 0 || strings.Contains(out, "forbidden-thing") || !strings.Contains(out, "from the file, not shown") {
		t.Errorf("a dry run: exit %d\n%s", code, out)
	}

	dryRun(t, false)
	out, _ = capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, BodyFile: body}) })
	if len(door.sent) != 1 || door.sent[0].Args[argText] != text || door.sent[0].Args[argFromFile] == "" {
		t.Fatalf("handed to the worker: %+v\n%s", door.sent, out)
	}

	var got spec.EngineApplied
	out, _ = capture(t, func() int {
		got = doCommand(t.Context(), p.file, door.sent[0])
		return 0
	})
	want := "NOW (builder): 03:07Z " + text + "\n"
	if got.Code != 0 || f.Files["docs/runs/2026-12-09.md"] != want {
		t.Errorf("the worker: %+v, the log %q, want %q", got, f.Files["docs/runs/2026-12-09.md"], want)
	}
	if said := out + lastAction(got).Action + lastAction(got).Reason; strings.Contains(said, "forbidden-thing") {
		t.Errorf("the worker said the line:\n%s", said)
	}
}

// A file that is missing, empty, too long, of two lines or not text is
// refused saying which, as is a text beside it, and nothing is handed on.
//
// What it costs when this fails: a broken line is written to a pushed log, or
// a seat can't tell why its line was refused.
func TestANowLinesFileSaysWhatIsWrongWithIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the agent and the door
	p := newProject(t, logNowRoster)
	swap(t, &logNowAgent, func() string { return "builder" })
	door := logNowDoor(t)
	dryRun(t, false)
	for _, c := range []struct {
		name, path, text, want string
	}{
		{name: "missing", path: filepath.Join(isolate.TempDir(t), "none"), want: "could not read the line's file"},
		{name: "empty", path: lineFile(t, " \r\n"), want: "is empty"},
		{name: "too long", path: lineFile(t, strings.Repeat("a", maxNowLine+1)), want: "holds at most"},
		{name: "two lines", path: lineFile(t, "one\ntwo\n"), want: "one line"},
		{name: "not text", path: lineFile(t, "\xff\xfea\x00"), want: "UTF-8"},
		{name: "a text too", path: lineFile(t, "one"), text: "two", want: "not both"},
	} {
		out, code := capture(t, func() int {
			return LogNow(t.Context(), LogNowOptions{File: p.file, BodyFile: c.path, Text: c.text})
		})
		if code == 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), c.want) || len(door.sent) != 0 {
			t.Errorf("%s: exit %d, %d handed on, want %q in\n%s", c.name, code, len(door.sent), c.want, out)
		}
	}
}

// A line that holds what looks like a secret is refused, however it was
// given, naming the rule and never the secret.
//
// What it costs when this fails: a token is pushed to the run log.
func TestANowLineHoldingASecretIsRefused(t *testing.T) { //nolint:paralleltest // serial: it swaps the agent and the door
	p := newProject(t, logNowRoster)
	swap(t, &logNowAgent, func() string { return "builder" })
	door := logNowDoor(t)
	dryRun(t, false)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	for _, o := range []LogNowOptions{
		{File: p.file, Text: "the key is " + secret},
		{File: p.file, BodyFile: lineFile(t, "the key is "+secret)},
	} {
		out, code := capture(t, func() int { return LogNow(t.Context(), o) })
		if code == 0 || !strings.Contains(out, "github-pat") || strings.Contains(out, secret) || len(door.sent) != 0 {
			t.Errorf("exit %d, %d handed on:\n%s", code, len(door.sent), out)
		}
	}
}
