package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A member over its limit is judged by how busy the machine was while it ran, not by the
// half second after it alone: a scan on a PC that was full during it and just under the share
// at its end is not measured. On a quiet PC it is red, and says first that only its time was
// over. A finding is red at any load, and a member that fills the CPUs itself, a test, is not
// excused by its own work.
//
// What it costs when this fails: a clean commit is refused on a busy PC, and a person looks
// for a leak that isn't there; or a finding passes because the PC was busy.
func TestAnOverrunIsJudgedByTheRunAndNotItsEnd(t *testing.T) {
	t.Parallel()
	// hatch's lines for the case seen: 3 s of 2 s, 7.9 of 12 CPUs busy after it, under 0.7.
	const over = "budget: secrets-staged took 3 s of 2 s\nbudget: 7.9 of 12 CPUs busy after secrets-staged\n" +
		"hatch budget: secrets-staged is over its budget\nexit 1\n"
	for name, c := range map[string]struct {
		kind, rc string
		during   []float64
		want     string
		code     int
	}{
		"busy during, under the share at its end": {"scan", "0", []float64{12, 11.8, 7.8}, "ok, " + excused, 0},
		"a quiet PC":                         {"scan", "0", []float64{1.2, 0.8, 1}, overTime, 1},
		"a finding on a busy PC":             {"scan", "1", []float64{12, 12, 12}, "red: exit 1", 1},
		"no reading, as with a load average": {"scan", "0", nil, overTime, 1},
		"a test's own work":                  {"tests", "0", []float64{12, 12, 12}, overTime, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			members := filepath.Join(dir, "members.yaml")
			row := "format: 1\nmembers:\n  - {id: secrets-staged, tier: pre-commit, kind: " + c.kind + ", run: x, cost: 2, os: [darwin], net: false}\n"
			if err := os.WriteFile(members, []byte(row), 0o600); err != nil {
				t.Fatal(err)
			}
			in, end := io.Pipe()
			reads := 0
			read := func(ctx context.Context, _ time.Duration) (load.BusyReading, error) {
				if reads < len(c.during) {
					reads++
					return load.BusyReading{Busy: c.during[reads-1], CPUs: 12}, nil
				}
				_, _ = io.WriteString(end, "no leaks found\n")
				_ = end.Close() // the command ends once every reading planted is taken
				if len(c.during) == 0 {
					return load.BusyReading{}, errors.ErrUnsupported
				}
				<-ctx.Done()
				return load.BusyReading{}, ctx.Err()
			}
			var screen, errs, said bytes.Buffer
			if code := logged(t.Context(), filepath.Join(dir, "secrets-staged"), in, read, &lines{w: &screen}, &lines{w: &errs}); code != 0 {
				t.Fatalf("gate log exited %d: %s", code, errs.String())
			}
			if got, _ := readIn(dir, "secrets-staged.log"); got != "no leaks found\n" || screen.String() != got {
				t.Errorf("the log holds %q and the screen %q, want the member's output in both", got, screen.String())
			}
			for name, text := range map[string]string{"secrets-staged.rc": c.rc + "\n", "secrets-staged.budget": over} {
				if err := writeIn(dir, name, text); err != nil {
					t.Fatal(err)
				}
			}
			if code := run([]string{"-out", dir, "-members", members, "busy", "secrets-staged", "0.7"}, &said, &errs); code != 0 {
				t.Fatalf("gate busy exited %d: %s", code, errs.String())
			}
			code := run([]string{"-out", dir, "-members", members, "summary", "pre-commit"}, &said, &errs)
			if code != c.code || !strings.Contains(said.String(), "secrets-staged     "+c.want) {
				t.Errorf("the summary exited %d, want %d and %q:\n%s", code, c.code, c.want, said.String())
			}
			if c.want == overTime && strings.Contains(said.String(), "first line:") {
				t.Errorf("a refusal for time quotes the member's output as if it had found something:\n%s", said.String())
			}
		})
	}
}

// The Taskfile hands each member's reading to its verdict: one that slept past its limit with
// a machine busy while it ran is not measured. The command writes the reading itself where the
// system gives none; on Windows gate log's own takes its place, above so small a share too.
//
// What it costs when this fails: the rule above holds in the helper and no push asks it.
func TestTheTaskfileAsksHowBusyTheRunWas(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		tasks: `  slept-tier:
    deps: [slept]
    cmds: [{task: summary, vars: {TIER: pre-push}}]
  slept: {cmds: [{task: member, vars: {ID: slept, CMD: 'echo 9.1/12 > {{.OUT}}/slept.busy; sleep 3'}}]}
`,
		members: member("slept", "pre-push", 1, ""),
		budgets: limit("slept", 1),
	})
	if out, code := p.run(t, nil, "slept-tier", "LOAD=1000", "BUSY=0.000001"); code != 0 || !strings.Contains(out, "ok, "+excused) {
		t.Errorf("a member over its limit on a busy machine: exit %d, want ok, %s\n%s", code, excused, out)
	}
	if out, code := p.run(t, nil, "slept-tier", "LOAD=1000", "BUSY="); code == 0 || !strings.Contains(out, overTime) {
		t.Errorf("the control, with no share to forgive by: exit %d, want %q\n%s", code, overTime, out)
	}
}
