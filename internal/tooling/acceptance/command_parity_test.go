package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// parityActions are ruling 80's eleven: every fleet action a form may take,
// each through the CLI's own path. A form gets no action the CLI lacks, and
// reaches the refusal the CLI gives.
var parityActions = []string{"plan", "apply", "start", "stop", "park", "release", "send", "phase", "job", "answer", "approve"}

// parityRows are the table's rows: for each action, the line its direct
// path is run with on the made-up machine, chosen so the action refuses.
// An action ticket that moves an action onto the Write or Approvals API
// adds its own test against its row's golden, and never edits this table.
var parityRows = map[string][]string{
	"plan":    {"fleet", "start", "-n"},
	"apply":   {"fleet", "start"},
	"start":   {"agent", "start", "builder-1"},
	"stop":    {"agent", "stop", "builder-1"},
	"park":    {"agent", "pause", "builder-1"},
	"release": {"agent", "send", "--held", "builder-1"},
	"send":    {"agent", "send", "builder-1", "a note"},
	"phase":   {"phase", "paused"},
	"job":     {"job", "heavy-test", "--", "true"},
	"answer":  {"answer", "d-1", "yes"},
	"approve": {"approve", "d-1"},
}

// Ruling 80's parity table, one golden per action in
// testdata/command_parity/table/<action>.txt: the line run, the exit code,
// what each stream said and the ledger lines the run appended, from the
// direct path on the made-up machine (a tidy fleet, set up, nothing running,
// a machine cap of 0), each row on a machine of its own. Every action has a
// row and a golden, and no golden is left over.
// An action with no command records the CLI's own refusal of it.
//
// What it costs when this fails: a form is given an action the CLI does not
// have, or reaches a different refusal from the terminal's, and nobody sees
// the two part.
func TestCommandParity(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("testdata", "command_parity", "table")
	for _, a := range parityActions {
		if _, ok := parityRows[a]; !ok {
			t.Errorf("the parity table has no row for %s, one of ruling 80's eleven actions", a)
		}
	}
	for a := range parityRows {
		if !slices.Contains(parityActions, a) {
			t.Errorf("the parity table has a row for %s, which is not one of ruling 80's actions", a)
		}
	}
	goldens, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range goldens {
		if a := strings.TrimSuffix(filepath.Base(g), ".txt"); !slices.Contains(parityActions, a) {
			t.Errorf("%s is the golden of no action: delete it", g)
		}
	}
	for _, a := range parityActions {
		args, ok := parityRows[a]
		if !ok {
			continue
		}
		t.Run(a, func(t *testing.T) {
			t.Parallel()
			got := parityRun(t, a, args)
			p := filepath.Join(dir, a+".txt")
			if os.Getenv("SKEIN_GOLDEN") == "write" {
				if err := os.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("%s: no golden for its row (%v): SKEIN_GOLDEN=write go test -tags acceptance -run TestCommandParity writes it", a, err)
			}
			if string(want) != got {
				t.Errorf("%s: the direct path no longer gives %s, first at line %d:\n--- got\n%s\n--- want\n%s", a, p, firstDiff(string(want), got), got, want)
			}
		})
	}
}

// parityRun runs action's line on a machine of its own, so no row reads
// what another left: a tidy fleet set up, nothing running, and a machine
// cap of 0, so a start is held by R4's first machine check.
func parityRun(t *testing.T, action string, args []string) string {
	t.Helper()
	_, env, run := fleetMachine(t) // the table reads the ledger, which the Engine keeps
	setUpTidy(t, env, run)
	machineToml := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(machineToml), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(machineToml, enginetest.Machine("cap = 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := ledgerLines(t, env)
	r := run(args...)
	return parityRow(action, args, r, ledgerLines(t, env)[len(before):], env)
}

// ledgerLines are the ledger's lines now, each with its members in
// ledger.Line's order, where the Engine sends them in the order of their
// names, and without its machine, which is the host's name.
func ledgerLines(t *testing.T, env map[string]string) []string {
	t.Helper()
	out := lines(enginetest.Ledger(t, env, "tidy"))
	type plain ledger.Line // its fields, without the order it was read in
	for i, s := range out {
		var l ledger.Line
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			t.Fatalf("a ledger line: %v: %s", err, s)
		}
		l.Machine = ""
		b, err := json.Marshal(plain(l))
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(b)
	}
	return out
}

var (
	parityTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	parityPid  = regexp.MustCompile(`"pid":\d+`)
	// parityWriter is the Engine's process in skein-database's line that it
	// may write, which stands before a fleet's first write
	parityWriter = regexp.MustCompile(`skein-engine, process \d+ since`)
	parityNote   = regexp.MustCompile(`\bsend-[0-9a-f]{8}\b`)
	// parityCount is the count line a command opens on, whose figures wait on
	// whether a round has put its reading yet: cmd's tests hold its words.
	parityCount = regexp.MustCompile(`(?m)^tidy(?:   .*)?\n(picked by .*\n)?\n`)
	parityHHMM  = regexp.MustCompile(`\b\d\d:\d\dZ\b`)
	// a chained line's digest and hashes cover its time and machine, so
	// they move with each run; its seq is the row's own, and a first line's
	// prev_hash, Genesis, is the same on every run: both are kept
	parityHash = regexp.MustCompile(`"(payload_digest|prev_hash|hash)":"[0-9a-f]{64}"`)
)

// parityRow is one action's golden: the line, the exit code, both streams
// and the ledger lines, with the run's folders, times, pids and a chained
// line's hashes named instead of their values, which move with each run.
func parityRow(action string, args []string, r clitest.Result, ledger []string, env map[string]string) string {
	s := fmt.Sprintf("action %s\nrun    skein %s\nexit   %d\n--- stdout\n%s--- stderr\n%s--- ledger\n", action, strings.Join(args, " "), r.Code,
		parityCount.ReplaceAllString(banner.ReplaceAllString(r.Stdout, ""), ""), r.Stderr)
	for _, l := range ledger {
		s += l + "\n"
	}
	keys := make([]string, 0, len(env))
	for k, v := range env {
		if strings.HasPrefix(v, "/") {
			keys = append(keys, k)
		}
	}
	// the longest folder first, so one inside another is named as itself
	slices.SortFunc(keys, func(a, b string) int { return len(env[b]) - len(env[a]) })
	for _, k := range keys {
		s = strings.ReplaceAll(s, env[k], "$"+k)
	}
	s = parityTime.ReplaceAllString(s, "<time>")
	s = parityWriter.ReplaceAllString(s, "skein-engine, process <pid> since")
	s = parityNote.ReplaceAllString(s, "send-<id>")
	s = parityHHMM.ReplaceAllString(s, "<hh:mm>Z")
	s = parityHash.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasSuffix(m, `"`+strings.Repeat("0", 64)+`"`) {
			return m
		}
		return m[:strings.LastIndex(m[:len(m)-1], `"`)+1] + `<hash>"`
	})
	return parityPid.ReplaceAllString(s, `"pid":<pid>`)
}
