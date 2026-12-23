package words

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// golden are the refusals today's guards build, as they word them with
// made-up values: R4's checks (internal/domain/guard) and the hook's
// guards (internal/domain/guard's gate and ask, internal/hook's rate, held
// and kill, and internal/jobs' heavy-job slot), a row per code.
var golden = map[ReasonCode][]string{
	ReasonCap: {
		"cap 4 reached (4 running)",
		"the fleet's cap is 0, and skein.toml must give one of at least 1",
		"the project's cap is 0, and skein.toml must give one of at least 1", // as rows before 0.6 say it
		"what runs was not counted",
		"what runs could not be counted: claude agents --json: exit status 1",
	},
	ReasonShare: {
		"team core is not in skein.toml's [teams]",
		"team core's share 0.5 of cap 8 is 4, and 4 run",
	},
	ReasonKindMax: {"kind builder runs 3 of its max 3"},
	ReasonPhase: {
		"the phase could not be read: git fetch: could not read from remote repository",
		`phase "frozen" has no [states.frozen] table in skein.toml, so what it allows is not known`,
		"phase paused allows no builder",
	},
	ReasonMachineCap: {
		"the machine's sessions were not counted",
		"the machine's sessions could not be counted: ps: exit status 1",
		"machine cap 12 reached (acme 9, tidy 3)",
		"the machine's cap could not be derived: machine.toml: no such file",
		"machine cap 12: other fleets' floors keep 4 of its places, and 3 are free (acme 9)",
	},
	ReasonMemory: {
		"the machine's memory reader is missing",
		"pressure: the system's memory pressure could not be read",
		"memory: pressure is warn, and machine.toml refuses at warn",
		"swap_used: swap in use could not be read",
		"memory: swap in use is 2.5 GB, above swap_used 2 GB",
		"available: what is available could not be read",
		"memory: 300 MB short of the 2.0 GB floor (1.7 GB available, 600 MB taken by this round, this start builder's p95 of 600 MB over 12 samples)",
	},
	ReasonDisk: {
		"the machine's disk reader is missing",
		`disk: [disk] available "lots" is not a size`,
		"disk: the free space of /home/someone/.local/state/skein could not be read: statfs: input/output error",
		"disk below floor: 5.0 GB free on /home/someone/.local/state/skein, under skein's default floor of 20G",
	},
	ReasonAccount: {
		"limit, until 14:40 today (5-hour window resets): work is at 97% of its 5-hour limit, and account_reserve is 95%",
		"limit, until Sat 1 Nov 13:59Z (7-day window resets): work is at 99% of its 7-day limit, and every account is at or above account_reserve, 95%",
		"which account builder-2 runs on: the roster's account home is not on this machine",
		"work's usage was read 2h0m0s ago, more than 30m0s",
		"work is at 96% of its 5-hour limit, and its reset was not read",
		"work: the switcher has not read its usage",
		"work: a window was not read",
	},
	ReasonHolder: {
		"held: session 0f3a9c1d is already held by pid 4242 (started 09:12), resumed by hand outside skein: a second process would append to the same transcript, so builder-2's notes are held until that process ends, and skein then delivers them and resumes its conversation",
		"who holds session 0f3a9c1d: ps: exit status 1",
	},
	ReasonSetup: {
		"setup failed: the setup step ended exit 1 at 09:12; skein warm builder-2 --apply runs it again",
		"builder-2's setup record: open setup.json: permission denied",
	},
	ReasonGateDeny: {
		"skein gate: the hook's payload could not be read, so the command is held: unexpected end of JSON input",
		"skein gate: the roster could not be read, so the gate holds every push until it can: open skein.toml: no such file or directory",
		"skein gate: the phase could not be read, so Bash(git push:*) is held until it can: git fetch: exit status 128",
		"skein gate: could not read what this push carries, so it is held: git log: exit status 128 (phase paused, held by the operator)",
		"skein gate: this push carries nothing yet, so the gate can't tell whether it is only docs/**. Commit first, then run git push in a command of its own: a push carrying only docs/** goes through in this phase, and any other is held (phase paused, held by the operator)",
		"skein gate: the phase holds this push, which carries cmd/main.go, outside docs/**, the only paths it lets through. Don't retry it: tell your lead in one message if the work needs it (phase paused, held by the operator)",
		"skein gate: the phase is paused (held by the operator), and it lets Bash(git push:*) reach only no repo. This command, to example/acme, is held until the phase changes: don't retry it. Tell your lead in one message if the work needs it.",
	},
	ReasonAskDeny: {
		"Questions go to your lead. (skein: the hook's payload could not be read, so the question is refused: unexpected end of JSON input)",
		"Questions go to your lead. (skein: the roster could not be read, and an unread phase may be unattended: open skein.toml: permission denied)",
		"Questions go to your lead. (skein: the phase could not be read, and an unread phase may be unattended: git fetch: exit status 128)",
		"Questions go to your lead. (skein: phase building, unattended: questions go to your lead)",
	},
	ReasonRateDeny: {
		"batch it: one message per checkpoint. You sent hub 7 messages in the last 10m0s, and the limit is 6. Put what you have into one message at your next checkpoint.",
		"stopped: you sent hub 30 messages in the last 10m0s, and 30 is the ceiling, past which a sender is taken to be in a loop. Nothing more to hub goes until the window clears.",
	},
	ReasonKillDeny: {
		"skein: the roster denies Bash(pkill *): pkill ends every process on the machine that answers to it, other agents' runs among them (G-523). skein job stop ends your own heavy runs, each by the slot it holds, and skein job stop <name> one job's; skein job lists every run and whose it is",
		"skein: the roster denies Bash(killall:*): killall ends every process on the machine that answers to it, other agents' runs among them (G-523). skein job stop ends your own heavy runs, each by the slot it holds, and skein job stop <name> one job's; skein job lists every run and whose it is",
	},
	ReasonHeavySlotDeny: {
		"skein: this line can't be read as a shell line (bash: line not parsed: 2:13: invalid parameter name), so its text is matched, and this in it is held for the machine's heavy-test slot (machine.toml [jobs.heavy-test]): make e2e. If the line runs that, run it under skein job heavy-test, as a command of its own; if it only names it, rewrite what can't be read",
		"skein: sh -s reads its script where the hook can't see it (a pipe, a file or the terminal), so it may run anything and is held for the machine's heavy-test slot (machine.toml [jobs.heavy-test]). Run it as: skein job heavy-test -- sh -s. A script given with -c or as a heredoc is read instead",
		"skein: make check takes the machine's slot itself. Run it bare, without skein job: wrapped, it holds a slot while its gates wait behind it for another (B-681)",
		"skein: make e2e needs the machine's heavy-test slot (machine.toml [jobs.heavy-test]), and skein job check holds the machine's check slot (machine.toml [jobs.check]). Run it under its own wrapper: skein job heavy-test -- make e2e",
		"skein: make e2e needs the machine's heavy-test slot (machine.toml [jobs.heavy-test]); make fuzz needs a slot of the machine's cpu pool (machine.toml [pools.cpu], job fuzz). One wrapper holds one job's slot: run each part under its own skein job",
		"skein: make e2e needs the machine's heavy-test slot (machine.toml [jobs.heavy-test]). Run it as: skein job heavy-test -- make e2e",
		"skein: make fuzz needs a slot of the machine's cpu pool (machine.toml [pools.cpu], job fuzz). Run it as: skein job fuzz -- make fuzz. Run that way it is queued, not refused, at no token cost, and starts by itself when the slot frees: held now by builder-2 since 09:12",
	},
	ReasonLandDeny: {
		"skein gate: could not tell whether this push lands a tree with a verdict, so it is held: the push names what it sends in a way the gate does not read (--all, --mirror or a pattern). Push the branch by name",
		"skein gate: could not tell whether this push lands a tree with a verdict, so it goes through, recorded: git symbolic-ref: exit status 128",
		"skein gate: could not tell whether this push lands a tree with a verdict, so it is held: the run logs could not be read: fetch origin: exit status 128",
		"skein gate: this push lands tree 0123456789ab (commit 89abcdef0123) on main, and no E2E proof of it is in the run logs: neither a train line (tree <hash>: train on= start= end= go= ... bin=) nor a proven line (proven <ticket> at <sha> — tree <hash>: ...), the lines skein proven reads (a skipped or failed run is none). It is held: don't retry it. The nearest commit with a verdict is 4567890abcde: land that instead (git push origin 4567890abcde:main). Or ask the E2E role to prove this tree.",
	},
	ReasonHeld: {
		"held for builder-2; skein wakes it and delivers this as its first prompt. Nothing more to do: a round of the Engine's wakes it, and where the Engine doesn't look after the fleet, skein agent send builder-2 --held --apply does. It is n-01J: skein agent send builder-2 --withdraw n-01J --apply takes it back while it is held, and it is dropped if its ticket closes or moves",
		"held for builder-2, which a person stopped (skein operator, 09:12): nothing wakes it, and the message waits in its inbox until skein agent start builder-2 --apply, which its lead or the operator runs. It is n-01J: skein agent send builder-2 --withdraw n-01J --apply takes it back while it is held, and it is dropped if its ticket closes or moves",
		"held for builder-2: you are past message_max to it in the window, so this joins the notes waiting in its inbox, which skein delivers together as one at its next delivery. Nothing is lost; still, batch what comes next into one message at your next checkpoint. It is msg-tu7: skein agent send builder-2 --withdraw msg-tu7 --apply takes it back while it is held",
		"held for builder-2: the operator is focused on it until 10:12, and the operator's focus is not cut by an agent's message. skein delivers this when the focus ends, and nothing is dropped. It is n-01J: skein agent send builder-2 --withdraw n-01J --apply takes it back while it is held, and it is dropped if its ticket closes or moves",
	},
}

// The guards' refusals that carry only an error's own words, which no
// wording can tell from any other sentence: they map to a legacy code.
var errorOnly = []string{"%v", "%s"}

// Each refusal of R4's checks and of the hook's guards in the golden set
// maps to its listed code, and every code has a row; every refusal format
// R4's guards build, filled in, maps to a listed code too, so a new
// sentence in internal/domain/guard is in a wording before it lands (12.2
// decisions.reason).
//
// What it costs when this fails: a feeder stores a refusal as legacy:… and
// the view's count of starts the cap or the memory held reads 0.
func TestReasonCodes(t *testing.T) {
	for _, c := range ReasonCodes {
		if len(golden[c]) == 0 {
			t.Errorf("code %s has no sentence in the golden set", c)
		}
		if !ReasonOK(string(c)) {
			t.Errorf("code %s is not ReasonOK", c)
		}
	}
	for code, sentences := range golden {
		for _, s := range sentences {
			if got := ReasonOf(s); got != code {
				t.Errorf("ReasonOf(%q) = %s, want %s", s, got, code)
			}
		}
	}
	formats := refusalFormats(t, "../guard")
	if len(formats) < 15 {
		t.Fatalf("read %d refusal formats in internal/domain/guard, too few to be all of them", len(formats))
	}
	for _, f := range formats {
		if slices.Contains(errorOnly, f.format) {
			continue
		}
		if got := ReasonOf(fill(f.format)); strings.HasPrefix(string(got), LegacyPrefix) {
			t.Errorf("%s builds %q, which no wording maps to a code (%s)", f.at, f.format, got)
		}
	}
	if got := ReasonOf(""); got != "" {
		t.Errorf("no sentence is no reason, got %q", got)
	}
}

// A sentence no wording matches is legacy: and the first 12 hex of its
// sha256, exactly as written: the same sentence always the same code, and
// one a space apart another.
//
// What it costs when this fails: one refusal counts as many in the index,
// or two as one.
func TestLegacyReasonDigest(t *testing.T) {
	s := "the kill guard holds pkill -f, which reaches every agent's jobs"
	got := ReasonOf(s)
	for range 3 {
		if again := ReasonOf(s); again != got {
			t.Errorf("the same sentence mapped to %s, then %s", got, again)
		}
	}
	if got != "legacy:23bb7bc35a6d" { // shasum -a 256 of the sentence, its first 12 hex
		t.Errorf("ReasonOf(%q) = %q, want legacy:23bb7bc35a6d", s, got)
	}
	if want := Legacy(s); got != want {
		t.Errorf("ReasonOf is %s and Legacy %s", got, want)
	}
	if other := ReasonOf(s + " "); other == got {
		t.Errorf("a sentence with a trailing space is another, and maps to the same %s", got)
	}
	if !ReasonOK(string(got)) || ReasonOK("legacy:XYZ") || ReasonOK("legacy:23BB7BC35A6D") || ReasonOK("too_full") {
		t.Errorf("ReasonOK takes a listed code or legacy: and 12 lower hex, nothing else")
	}
}

// skein's own step origin, unsplit, is listed, and no Go file of the engine
// writes an origin as a literal the list does not hold, or writes
// "unsplit" itself rather than the constant (12.1 principle 10).
//
// What it covers: every non-test .go file under cmd/ and internal/, outside
// testdata, read as Go: a field or map key named origin (any case) given a
// string literal, assigned one, or compared with one, and the literal
// "unsplit" anywhere but here.
//
// What it costs when this fails: a feeder writes an origin the index's
// queries never ask for, and those steps fall out of every count by origin.
func TestEveryOriginIsListed(t *testing.T) {
	if !slices.Contains(Origins(), "unsplit") {
		t.Errorf("unsplit is not in Origins: %v", Origins())
	}
	planted := "package x\nfunc f(s *S) {\n\t_ = S{Origin: \"human\"}\n\ts.origin = \"peer\"\n\t_ = map[string]any{\"origin\": \"cron\"}\n\tif s.Origin == \"system\" {}\n\t_ = \"unsplit\"\n\t_ = S{Origin: \"unsplit\"}\n}\n"
	got := originFaults(t, "x.go", []byte(planted))
	if want := []string{"x.go:3 origin \"human\"", "x.go:4 origin \"peer\"", "x.go:5 origin \"cron\"", "x.go:6 origin \"system\"",
		"x.go:7 \"unsplit\" outside reasons.go", "x.go:8 \"unsplit\" outside reasons.go"}; !slices.Equal(got, want) {
		t.Errorf("the planted file's faults are %q, want %q", got, want)
	}
	root := "../../.."
	read := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			read++
			rel, _ := filepath.Rel(root, path) //nolint:errcheck // path is under root
			if rel == filepath.Join("internal", "domain", "words", "reasons.go") {
				return nil
			}
			for _, f := range originFaults(t, rel, src) {
				t.Error(f)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 300 {
		t.Errorf("read %d Go files of the engine, too few to be all of them", read)
	}
}

// originFaults are file's origin literals the list does not hold, and its
// "unsplit" literals, as "<file>:<line> …".
func originFaults(t *testing.T, file string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	var out []string
	check := func(name ast.Expr, value ast.Expr) {
		lit, ok := value.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || !named(name) {
			return
		}
		v, _ := strconv.Unquote(lit.Value)                                                   // the parser read it as a string
		if v != "" && v != string(OriginUnsplit) && !slices.Contains(Origins(), Origin(v)) { // "" is none, no origin
			out = append(out, file+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)+" origin "+lit.Value)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			check(n.Key, n.Value)
		case *ast.AssignStmt:
			for i := range min(len(n.Lhs), len(n.Rhs)) {
				check(n.Lhs[i], n.Rhs[i])
			}
		case *ast.BinaryExpr:
			if n.Op == token.EQL || n.Op == token.NEQ {
				check(n.X, n.Y)
				check(n.Y, n.X)
			}
		case *ast.BasicLit:
			if n.Kind == token.STRING && n.Value == strconv.Quote(string(OriginUnsplit)) {
				out = append(out, file+":"+strconv.Itoa(fset.Position(n.Pos()).Line)+" \"unsplit\" outside reasons.go")
			}
		}
		return true
	})
	return out
}

// named is whether e names an origin: an identifier or a field called
// origin in any case, or a string key "origin".
func named(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return strings.EqualFold(e.Name, "origin")
	case *ast.SelectorExpr:
		return strings.EqualFold(e.Sel.Name, "origin")
	case *ast.BasicLit:
		return e.Kind == token.STRING && strings.EqualFold(e.Value, `"origin"`)
	}
	return false
}

// A refusalFormat is one format a guard refuses with, and where.
type refusalFormat struct{ at, format string }

// refusalFormats are the format literals dir's guards pass to refusedV
// and unreadV, the two every refusal of R4's checks goes through but the
// account's limit and the holder's.
func refusalFormats(t *testing.T, dir string) []refusalFormat {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []refusalFormat
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			if id, ok := c.Fun.(*ast.Ident); !ok || (id.Name != "refusedV" && id.Name != "unreadV") {
				return true
			}
			if lit, ok := c.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				v, _ := strconv.Unquote(lit.Value) //nolint:errcheck // the parser read it as a string
				out = append(out, refusalFormat{filepath.Base(p) + ":" + strconv.Itoa(fset.Position(lit.Pos()).Line), v})
			}
			return true
		})
	}
	return out
}

// verb is a format verb, filled by fill with a made-up value of its kind.
var verb = regexp.MustCompile(`%(?:\.\d+)?[a-zA-Z%]`)

func fill(format string) string {
	return verb.ReplaceAllStringFunc(format, func(v string) string {
		switch v[len(v)-1] {
		case 'd':
			return "3"
		case 'g':
			return "0.5"
		case 'f':
			return "95"
		case 'q':
			return `"frozen"`
		case '%':
			return "%"
		}
		return "builder-2"
	})
}

// Every refusal of the landing rule, strict or not, is land_deny, though its
// sentence opens like the gate's: the rule's words are in the reason text,
// and the code says which guard spoke.
//
// What it costs when this fails: the record counts a held landing as the
// phase gate's, and no query can tell the two apart.
func TestTheLandGateHasAReasonCode(t *testing.T) {
	t.Parallel()
	for _, s := range golden[ReasonLandDeny] {
		if got := ReasonOf(s); got != ReasonLandDeny {
			t.Errorf("ReasonOf(%q) = %s, want %s", s, got, ReasonLandDeny)
		}
	}
	if got := ReasonOf("skein gate: the phase is paused (held by the operator), and it lets Bash(git push:*) reach only no repo."); got != ReasonGateDeny {
		t.Errorf("a phase gate sentence is %s, want %s", got, ReasonGateDeny)
	}
}
