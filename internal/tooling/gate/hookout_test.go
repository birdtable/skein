package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// Test (a release snapshot's smoke-install, 5 Dec): a gate run started inside another run keeps
// its results in a folder of its own. smoke-install ran goreleaser, whose hook ran task run
// IDS=licences; that run's reset emptied .tools/gate, the folder of the run around it, and took
// smoke-install's start note: gate started found none, hatch budget got no --since, and
// smoke-install came out red, "over its limit", after 27 s. In the release tier the same reset
// took every result written so far. smoke-install now runs task run IDS=licences itself.
//
// Each task run inside the Taskfile or .goreleaser.yaml's hooks is given the environment its line
// sets (env SKEIN_GATE_DIR=...) against a copy of the Taskfile, and its OUT must differ from the
// default's. The drive takes SKEIN_GATE_DIR out of each line, and the test names it.
//
// What it costs when this fails: task run IDS=smoke-install, and the release tier around it,
// come out red with results missing, after a green build.
func TestAGateRunInsideAnotherKeepsItsOwnResults(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{tasks: "  show-out:\n    cmds: ['echo out={{.OUT}}']\n"})
	// outOf is OUT under env, the hook's assignments through env(1), with the machine's own
	// SKEIN_ variables taken out.
	outOf := func(env []string) string {
		t.Helper()
		out, code := task(t, p.dir, append(testkit.Clean(os.Environ()), env...), "show-out")
		if code != 0 {
			t.Fatalf("task show-out under %v: exit %d\n%s", env, code, out)
		}
		m := regexp.MustCompile(`(?m)\bout=(\S+)$`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("task show-out under %v printed no out=\n%q", env, out)
		}
		return m[1]
	}
	def := outOf(nil)
	if !strings.HasSuffix(def, "/.tools/gate") {
		t.Fatalf("the default OUT is %s, not .tools/gate", def)
	}
	nested := regexp.MustCompile(`(?m)^\s*(?:- )?(env .*)task run .*$`)
	hooks := nested.FindAllStringSubmatch(read(t, ".goreleaser.yaml")+read(t, "Taskfile.yml"), -1)
	if len(hooks) == 0 {
		t.Fatal("no task run inside another in .goreleaser.yaml or the Taskfile: the test reads nothing")
	}
	for _, h := range hooks {
		var env, drive []string
		if rest, ok := strings.CutPrefix(h[1], "env "); ok {
			for f := range strings.FieldsSeq(rest) {
				if !strings.Contains(f, "=") {
					break
				}
				env = append(env, f)
				if !strings.HasPrefix(f, "SKEIN_GATE_DIR=") {
					drive = append(drive, f)
				}
			}
		}
		if got := outOf(env); got == def {
			t.Errorf("the hook %q writes its results in %s, the run around it's, and its reset empties it", strings.TrimSpace(h[0]), got)
		}
		if outOf(drive) != def {
			t.Errorf("the drive, %q without SKEIN_GATE_DIR: OUT is not the default, so the test cannot tell", strings.TrimSpace(h[0]))
		}
	}
}
