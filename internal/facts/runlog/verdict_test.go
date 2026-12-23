package runlog

import (
	"strings"
	"testing"
)

// vsOf is text's verdicts, for a test that does not ask how many lines it
// rejected.
func vsOf(text, where string) []Verdict {
	vs, _ := Verdicts(text, where)
	return vs
}

// A subject with a hyphen in it is read whole. "proven
// shop-web#471 note" is subject shop-web#471 and note "note", never subject
// shop and the rest a note, with and without a note, an at, a dash, and
// hyphens at either end of the subject.
//
// What it costs when this fails: a proof of cart-web#471 is recorded for
// cart, and the ticket it proved reads as never proven.
func TestHyphenatedSubject(t *testing.T) {
	for line, want := range map[string]Verdict{
		"E2E (e2e): proven shop-web#471 note":                                   {Subject: "shop-web#471", Note: "note"},
		"E2E (e2e): proven cart-web#471 note":                                   {Subject: "cart-web#471", Note: "note"},
		"E2E (e2e): proven shop-web#471":                                        {Subject: "shop-web#471"},
		"E2E (e2e): proven shop-web#471.":                                       {Subject: "shop-web#471"},
		"E2E (e2e): proven shop-web#471 — the checkout, 14 steps":               {Subject: "shop-web#471", Note: "the checkout, 14 steps"},
		"E2E (e2e): proven shop-web#471 at 3f2a9c1":                             {Subject: "shop-web#471", SHA: "3f2a9c1"},
		"E2E (e2e): proven shop-web#471 at 3f2a9c1 — tree d94de7d: make verify": {Subject: "shop-web#471", SHA: "3f2a9c1", Note: "tree d94de7d: make verify"},
		"E2E (e2e-2): failed a-b-c-d#9 -- the cart total":                       {Subject: "a-b-c-d#9", Note: "the cart total"},
		"- 06:12 E2E (e2e): waiting web-#1 note":                                {Subject: "web-#1", Note: "note"},
		"E2E (e2e): proven x-y-":                                                {Subject: "x-y-"},
		"E2E (e2e): proven x":                                                   {Subject: "x"},
	} {
		v, ok := ParseVerdict(line)
		if !ok || v.Subject != want.Subject || v.SHA != want.SHA || v.Note != want.Note {
			t.Errorf("%q: %v subject %q sha %q note %q, want subject %q sha %q note %q", line, ok, v.Subject, v.SHA, v.Note, want.Subject, want.SHA, want.Note)
		}
	}
	vs, rejected := Verdicts("E2E (e2e): proven cart-web#471 note\nE2E (e2e): failed cart-web#472\n", "docs/runs/d.md")
	if rejected != 0 || len(vs) != 2 || vs[0].Subject != "cart-web#471" || vs[1].Subject != "cart-web#472" || vs[1].Where != "docs/runs/d.md:2" {
		t.Errorf("Verdicts: %d rejected, %+v", rejected, vs)
	}
}

// Verdicts returns how many verdict-shaped lines it did not read,
// so a rejected line is never silent: a verdict word it doesn't know, no
// subject, an agent's name a roster refuses, a line past MaxVerdictLine.
// Prose that only names the E2E role, and lines with nothing of a verdict,
// are not counted; a log of well-formed verdicts counts none. The report
// names each log's count among what it did not read.
//
// What it costs when this fails: a proof written "E2E (e2e): proved #41"
// is dropped, and #41 waits for a proof that was given.
func TestRejectedLinesAreCounted(t *testing.T) {
	rejected := []string{
		"E2E (e2e): proved shop#41",
		"E2E (e2e): maybe shop#43",
		"E2E (e2e): proven",
		"E2E (e2e): proven .",
		"E2E (E2E): proven shop#44",
		"E2E (): proven shop#45",
		"- E2E (e2e): " + strings.Repeat("x", MaxVerdictLine),
		"**E2E (e2e):** proven shop#46",
	}
	read := []string{
		"E2E (e2e): proven shop#41 at 3f2a9c1 — checkout",
		"E2E (e2e): failed shop-web#42",
	}
	prose := []string{
		"we asked E2E (e2e) about it",
		"the E2E role proved nothing tonight",
		"NOW (builder-2): shop#41, waiting on E2E",
		"",
	}
	text := strings.Join(append(append(append([]string{}, rejected...), read...), prose...), "\n")
	vs, n := Verdicts(text, "docs/runs/2026-11-01.md")
	if n != len(rejected) || len(vs) != len(read) {
		t.Errorf("%d rejected and %d read, want %d and %d: %+v", n, len(vs), len(rejected), len(read), vs)
	}
	for _, l := range rejected {
		if _, n := Verdicts(l, ""); n != 1 {
			t.Errorf("%.60q was not counted: %d", l, n)
		}
	}
	for _, l := range append(read, prose...) {
		if _, n := Verdicts(l, ""); n != 0 {
			t.Errorf("%.60q was counted as rejected", l)
		}
	}
	if got := RejectedLine(n, "docs/runs/2026-11-01.md"); got != "8 lines of docs/runs/2026-11-01.md open as an E2E verdict and do not read as one" {
		t.Errorf("the unread line: %q", got)
	}
	if RejectedLine(0, "x") != "" || !strings.HasPrefix(RejectedLine(1, "x"), "1 line of x opens") {
		t.Errorf("the unread line for 0 and 1: %q %q", RejectedLine(0, "x"), RejectedLine(1, "x"))
	}
}

// The verdict reader never panics; what it reads has an agent and a whole
// subject, one token with no space in it; a line it reads opens as a
// verdict does; and Verdicts reads or counts every verdict-shaped line,
// never both and never neither. testdata/fuzz holds the seeds,
// hyphen among them.
func FuzzParseVerdict(f *testing.F) {
	f.Add("E2E (e2e): proven shop#41 at 3f2a9c1 — ok")
	f.Add("E2E (x): failed")
	f.Add("E2E (e2e): proven x")
	f.Fuzz(func(t *testing.T, s string) {
		v, ok := ParseVerdict(s)
		if ok && (v.Subject == "" || v.Agent == "" || strings.ContainsAny(v.Subject, " \t\n") || !verdictShaped.MatchString(s)) {
			t.Errorf("%q: %+v", s, v)
		}
		vs, rejected := Verdicts(s, "")
		shaped := 0
		for _, l := range strings.Split(s, "\n") {
			if verdictShaped.MatchString(l) {
				shaped++
			}
		}
		if rejected < 0 || rejected > shaped || len(vs)+rejected < shaped {
			t.Errorf("%q: %d read, %d rejected, %d verdict-shaped", s, len(vs), rejected, shaped)
		}
	})
}

// A subject is a pull request (#41, shop-web#471) or a ref git would
// take (main, v0.1.1, skein/builder-2), and a line whose subject is neither
// is no verdict: it is counted among the rejected, as a verdict word it does
// not know is, never read as a proof of something no ref names.
//
// What it costs when this fails: "E2E (e2e): proven [#41] ..." is read as a
// proof of "[#41]", and a typo proves a tree under a subject nothing names.
func TestAVerdictWithASubjectThatIsNoRefIsRejected(t *testing.T) {
	for _, s := range []string{"#41", "shop-web#471", "acme#1", "main", "v0.1.1", "v0.1.1's", "skein/builder-2", "batch", "x-y-", "#41:"} {
		if _, n := Verdicts("E2E (e2e): proven "+s+" at 3f2a9c1 — tree d94de7d: make verify", ""); n != 0 {
			t.Errorf("%q, a ref or a pull request, was rejected", s)
		}
	}
	for _, s := range []string{"[#41]", "-x-", "a..b", "x~1", "HEAD^", "a:b", "*", "@", "/main", "main/", ".hidden", "x.lock", "x@{1}", "a//b", "who?"} {
		vs, n := Verdicts("E2E (e2e): proven "+s+" at 3f2a9c1 — tree d94de7d: make verify", "docs/runs/2026-11-01.md")
		if n != 1 || len(vs) != 0 {
			t.Errorf("%q, no ref and no pull request: %d rejected, read %+v", s, n, vs)
		}
	}
}

// A failed verdict naming a tree revokes every proof of it in the text, wherever the lines sit:
// run-log lines are written out of order, so a failure written above a proof would
// otherwise lose to it; and a retake of a failed tree proves nothing: one proof per
// tree. A failure naming another tree revokes nothing.
//
// What it costs when this fails: a tree whose run failed is let through the pre-push hook and
// landed, because its proof sat below the failure in the day's file.
func TestAFailedLineRevokesItsTreeWhereverItIs(t *testing.T) {
	const tree = "d94de7d0d94de7d0d94de7d0d94de7d0d94de7d0"
	proof := "E2E (e2e): proven #217 at a36f13f — tree d94de7d: make verify"
	linux := "E2E (e2e): proven #217 at a36f13f — tree d94de7d: go, race, accept, lint, fuzz"
	failed := "E2E (e2e): failed #217 at a36f13f — tree d94de7d: race timed out"
	other := "E2E (e2e): failed #218 at b47a24b — tree e05f08e: race timed out"
	for _, c := range []struct {
		name  string
		lines []string
		want  bool
	}{
		{"a proof alone", []string{proof}, true},
		{"a failure below the proof", []string{proof, failed}, false},
		{"a failure above the proof", []string{failed, proof}, false},
		{"a failure above the Linux box's proof", []string{failed, linux}, false},
		{"a retake after the failure", []string{proof, failed, proof}, false},
		{"a failure of another tree", []string{other, proof}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := ProvenTree(vsOf(strings.Join(c.lines, "\n"), "docs/runs/2026-11-01.md"), tree, owed()); ok != c.want {
				t.Errorf("ProvenTree = %v, want %v", ok, c.want)
			}
		})
	}
	// across files: a failure in another day's file revokes the tree too
	vs := append(vsOf(proof, "docs/runs/2026-11-02.md"), vsOf(failed, "docs/runs/2026-11-01.md")...)
	if _, ok := ProvenTree(vs, tree, owed()); ok {
		t.Error("a failure in another run-log file did not revoke the tree")
	}
}

// The Linux box's form proves its tree when the race detector reports a clean run in its own
// words, "no DATA RACE", after a comma or in a parenthesis. A refusal
// word that leads the clause or sits among the commands ("race skipped", "fuzz not run", a "no"
// among them, as in ", no timeouts"), and any nonzero failure count, still refuse it.
//
// What it costs when this fails: a true Linux proof that says the race run was clean is refused,
// and the push re-runs every gate; or a skipped command is taken for a proof.
func TestTheLinuxFormRefusesOnlyALeadingRefusalOrAFailedCount(t *testing.T) {
	for _, c := range []struct {
		note  string
		proof bool
	}{
		{"go, race, accept, lint, fuzz; no DATA RACE", true},
		{"go, race, accept, lint, fuzz, no DATA RACE", true},
		{"go, race, accept, lint, fuzz (no DATA RACE)", true},
		{"go, race (no DATA RACE), accept, lint, fuzz", true},
		{"go, race, accept, lint, fuzz, 0 failed", true},
		{"go, race skipped, accept, lint, fuzz", false},
		{"go, race, accept, lint, fuzz not run", false},
		{"go, race, accept, lint, fuzz, 1 failed", false},
		{"go, race 2 failed, accept, lint, fuzz", false},
		{"skipped: go, race, accept, lint, fuzz", false},
		{"go race accept lint and fuzz, no timeouts", false},
		{"go, race, accept, lint, fuzz, no data race", false},
		{"go, race, accept, lint", false},
	} {
		line := "E2E (e2e): proven #68 at 1111111 — tree 1a1a1a1: " + c.note
		if _, ok := ProvenTree(vsOf(line, "docs/runs/2026-11-01.md"), "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a", owed()); ok != c.proof {
			t.Errorf("%q proves its tree: %v, want %v", c.note, ok, c.proof)
		}
	}
}

// A line that opens with a space other than the ASCII ones, a vertical tab or
// a no-break space, is no verdict and no verdict-shaped line: ParseVerdict and
// the count of rejected lines read the same set of spaces.
//
// What it costs when this fails: a line the reader counts as neither read nor
// rejected, so a proof that is not a verdict passes without a word.
func TestAVerdictOpensAfterAsciiSpaceOnly(t *testing.T) {
	for _, s := range []string{"\vE2E (a): proven 0", " E2E (a): proven 0", " E2E (a): proven 0"} {
		if v, ok := ParseVerdict(s); ok || verdictShaped.MatchString(s) {
			t.Errorf("%q: read as %+v, shaped %v", s, v, verdictShaped.MatchString(s))
		}
	}
	if _, ok := ParseVerdict("\t E2E (a): proven 0\r"); !ok {
		t.Error("a verdict opened by tab and space and ended by CR is not read")
	}
}
