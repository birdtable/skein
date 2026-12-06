package runlog

// The E2E role's verdict, the proof of record: one line, in
// its run log or in a message it sends, of this form:
//
//	E2E (<agent>): <verdict> <subject> [at <sha>] [— <note>]
//
// verdict is proven, failed or waiting; subject is the thing proved, one
// word such as shop#41; sha is the commit the proof ran against, seven to
// forty hex; the note says what was run or what failed. A later verdict on
// the same subject replaces an earlier one.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The verdicts.
const (
	Proven  = spec.VerdictProven
	Failed  = spec.VerdictFailed
	Waiting = spec.VerdictWaiting
)

// A Verdict is one E2E line read: spec.Verdict, so that a reader outside the facts layer
// takes it without importing the parser.
type Verdict = spec.Verdict

// Reader is Verdicts with RejectedLine's words, as spec.VerdictReader: the parser a command
// hands a reader that may not import this package (#3408).
func Reader(text, where string) ([]Verdict, string) {
	vs, rejected := Verdicts(text, where)
	return vs, RejectedLine(rejected, where)
}

// The subject is the whole token after the verdict, so a hyphen inside it
// (acme-web#471) never splits it; what follows is read in ParseVerdict, with no
// optional group for the regexp to backtrack into the subject.
var verdictLine = regexp.MustCompile(`(?:^|[\s*_>-])E2E \(([a-z][a-z0-9-]{0,39})\):\s*(proven|failed|waiting)\s+(\S+)(?:\s+(.*))?$`)

// atSHA is the "at <sha>" that may open what follows the subject, the sha
// ending at a space, a dash or the end.
var atSHA = regexp.MustCompile(`^at\s+([0-9a-f]{7,40})(?:$|[\s—-])`)

// dashLead is the dash, spaced or not, that opens a note.
var dashLead = regexp.MustCompile(`^(?:—|--|-)\s*`)

// E2EVerdict is the E2E role's verdict line up to its
// subject, with verb in its place: `E2E (<agent>): <verb> <ticket> [at
// <sha>]`, the form DefaultVerdicts give the index. Its ticket is greedy
// and nothing after it is anchored, so a hyphen in it never ends it, as
// in ParseVerdict.
func E2EVerdict(verb string) string {
	return `(?:^|[\s*_>-])E2E \((?P<agent>[a-z][a-z0-9-]{0,39})\):\s*` + verb + `\s+(?P<ticket>\S+)(?:\s+at\s+(?P<sha>[0-9a-f]{7,40}))?`
}

// verdictShaped is a line that opens as a verdict does, "E2E (<agent>):",
// whatever follows: the lines Verdicts counts when they do not read as
// one. Prose that names the E2E role, "we asked E2E (e2e) about
// it", has no colon there and is not one.
var verdictShaped = regexp.MustCompile(`(?:^|[\s*_>-])E2E \([^)\n]{0,64}\):`)

// asciiSpace is the whitespace a verdict line may open and end with: the set
// verdictShaped's \s reads. A line that opens with another space or control
// character, a vertical tab or a no-break space, is neither a verdict nor
// verdict-shaped, so ParseVerdict and the count agree.
const asciiSpace = " \t\r\n\f"

// MaxVerdictLine is the longest line read for a verdict.
const MaxVerdictLine = 2000

// ParseVerdict is the verdict in one line, and false when it holds none.
func ParseVerdict(line string) (Verdict, bool) {
	t := strings.Trim(line, asciiSpace)
	if len(t) > MaxVerdictLine || !strings.Contains(t, "E2E (") {
		return Verdict{}, false
	}
	m := verdictLine.FindStringSubmatch(t)
	if m == nil {
		return Verdict{}, false
	}
	subject := strings.TrimRight(m[3], ".,;:")
	if !refOrPR(subject) {
		return Verdict{}, false
	}
	rest, sha := strings.TrimSpace(m[4]), ""
	if a := atSHA.FindStringSubmatch(rest); a != nil {
		sha = a[1]
		rest = strings.TrimSpace(rest[len("at"):])
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), sha))
	}
	rest = dashLead.ReplaceAllString(rest, "")
	return Verdict{Agent: m[1], Verdict: m[2], Subject: subject, SHA: sha, Note: strings.TrimSpace(rest)}, true
}

// prNumber is a pull request as a subject: #41, or shop-web#471.
var prNumber = regexp.MustCompile(`^(?:[A-Za-z0-9][A-Za-z0-9._-]*)?#[0-9]+$`)

// refOrPR is whether subject names a pull request or a ref, so a line whose
// subject is neither ("[#41]", "-x-", "a..b") is no verdict, and Verdicts
// counts it among the rejected. A ref is what git check-ref-format
// takes, one level allowed, that a command line would not read as a flag.
func refOrPR(subject string) bool {
	if prNumber.MatchString(subject) {
		return true
	}
	if subject == "" || subject == "@" || subject[0] == '-' || subject[0] == '/' || strings.HasSuffix(subject, "/") ||
		strings.HasSuffix(subject, ".") || strings.Contains(subject, "..") || strings.Contains(subject, "//") || strings.Contains(subject, "@{") {
		return false
	}
	for _, r := range subject {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			return false
		}
	}
	for c := range strings.SplitSeq(subject, "/") {
		if strings.HasPrefix(c, ".") || strings.HasSuffix(c, ".lock") {
			return false
		}
	}
	return true
}

// Verdicts are every verdict in text, each with where it was, and how many
// verdict-shaped lines it did not read: a line that opens as a verdict
// does and is not one (a verdict word it doesn't know, no subject, an
// agent's name skein.toml would refuse, past MaxVerdictLine). A rejected
// line is never silent: the caller says how many there were.
func Verdicts(text, where string) (vs []Verdict, rejected int) {
	for i, l := range strings.Split(text, "\n") {
		v, ok := ParseVerdict(l)
		if !ok {
			if verdictShaped.MatchString(l) {
				rejected++
			}
			continue
		}
		v.Where = where
		if where != "" && !strings.Contains(where, " ") {
			v.Where = (Line{File: where, N: i + 1}).Where()
		}
		vs = append(vs, v)
	}
	return vs, rejected
}

// RejectedLine is the words for rejected verdict-shaped lines of where,
// for a reader's unread list: "" for none.
func RejectedLine(rejected int, where string) string {
	switch rejected {
	case 0:
		return ""
	case 1:
		return "1 line of " + where + " opens as an E2E verdict and does not read as one"
	}
	return fmt.Sprintf("%d lines of %s open as an E2E verdict and do not read as one", rejected, where)
}

// Latest is each subject's last verdict, in the order first seen.
func Latest(vs []Verdict) []Verdict {
	idx := map[string]int{}
	var out []Verdict
	for _, v := range vs {
		if i, ok := idx[v.Subject]; ok {
			out[i] = v
			continue
		}
		idx[v.Subject] = len(out)
		out = append(out, v)
	}
	return out
}

// A tree is named in a verdict's note as "tree <hash>", seven to forty hex.
var treeMention = regexp.MustCompile(`\btree ([0-9a-f]{7,40})\b`)

// verifyRun is the one form a note proves a tree in: "tree <hash>: make verify", or "task
// verify" since the Taskfile replaced the Makefile (#3450; both read for a release), with an
// optional parenthesis after the hash ("tree d94de7d (with #220): make verify 374 s"), and
// whatever follows: a parenthesis ("(merged onto main ...)"), "on the Mac", ": gates". make
// verify is the run that does every gate make check does (check-all) and more. Anything else
// near the words ("no make verify in this line", "make verify skipped") proves nothing.
var verifyRun = regexp.MustCompile(`\btree ([0-9a-f]{7,40})(?: \([^)]*\))?: (?:make|task) verify\b`)

// undone is what, right after "make verify", takes the proof back: "make verify, skipped",
// "make verify - not run", "make verify (merged ...) failed". It is read at the start of what
// follows (verifyUndone), so a count later in the clause ("race 0 failed") or another clause
// ("no browser run") does not undo a proof. In doubt it is not proven.
var undone = regexp.MustCompile(`(?i)^(?:skip\w*|fail\w*|not|no|never|red|timed out|time out|abort\w*|broke\w*|didn|cannot|can't|without)\b|^n't`)

var (
	// afterVerify is what sits between "make verify" and a word that says it did not run:
	// an optional parenthesis and separators.
	afterVerify = regexp.MustCompile(`^\s*(?:\([^)]*\))?[\s,:—-]*`)
	// clauseEnd ends the clause "make verify" opens: a semicolon, or a full stop that ends a
	// sentence (not the dot in docs/register.md).
	clauseEnd = regexp.MustCompile(`;|\.(?:\s|$)`)
	// failedCount is a failure counted in the clause ("race 2 failed"); "0 failed" is not one.
	failedCount = regexp.MustCompile(`(?i)\b[1-9]\d* (?:\w+ )?fail\w*`)
)

// verifyUndone is whether rest, the note after "make verify", says it did not run or failed:
// a refusal word where the clause starts, or a nonzero failure count in the clause.
func verifyUndone(rest string) bool {
	clause := rest
	if ix := clauseEnd.FindStringIndex(clause); ix != nil {
		clause = clause[:ix[0]]
	}
	if undone.MatchString(clause[len(afterVerify.FindString(clause)):]) {
		return true
	}
	return failedCount.MatchString(clause)
}

// The commands a Linux box's proof names, each one a word of the note after "tree <hash>:":
// the Go tests, the race run, the acceptance suite, the lint gates and the fuzz targets. A line
// that lacks one proves nothing.
var linuxCommands = []string{"go", "race", "accept", "lint", "fuzz"}

// linuxRun is the form the Linux box's proof takes in a note: "tree <hash>: go, race, accept,
// lint, fuzz", with an optional parenthesis after the hash, and whatever follows the
// commands. What follows the colon is read by linuxUndone.
var linuxRun = regexp.MustCompile(`\btree ([0-9a-f]{7,40})(?: \([^)]*\))?: `)

// refusalWords say, among the commands, that one did not run or did not pass.
var refusalWords = regexp.MustCompile(`(?i)\b(?:skip\w*|not|no|never|without|red|aborted|timed|broke\w*)\b`)

// raceClean is the race detector's own report of a clean run, "no DATA RACE", in its own
// capitals: a report that the race run passed, not a refusal, so it is read out of the clause
// before refusalWords. Any other "no" among the commands still refuses.
var raceClean = regexp.MustCompile(`\bno DATA RACE\b`)

// linuxUndone is whether rest, the note after "tree <hash>: ", fails to name all five commands in
// its clause, or says one was skipped or failed: a refusal word, other than in the race
// detector's "no DATA RACE", or a nonzero failure count.
func linuxUndone(rest string) bool {
	clause := rest
	if ix := clauseEnd.FindStringIndex(clause); ix != nil {
		clause = clause[:ix[0]]
	}
	if refusalWords.MatchString(raceClean.ReplaceAllString(clause, "")) || failedCount.MatchString(clause) {
		return true
	}
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(clause), func(r rune) bool { return r < 'a' || r > 'z' }) {
		words[w] = true
	}
	for _, c := range linuxCommands {
		if !words[c] {
			return true
		}
	}
	return false
}

// ProvenTree is the verdict that proved tree, and false when none did: a proven
// verdict, in the order given, whose note names the tree ("tree <hash>", a prefix of
// tree) and says "tree <hash>: make verify" (verifyRun), or "tree <hash>: go, race, accept,
// lint, fuzz" for the Linux box's proof (linuxRun), and no failed verdict anywhere in vs
// that names the same tree: above the proof or below it, since run-log lines are written out of
// order, and a retake of a failed tree proves nothing: one proof per tree. It is by tree, not commit, so a merge commit that rewraps a proven tree
// counts. A note that names no tree, or only a run of something less than make verify (a live
// check, a parity run), or a Linux proof short of one of the five commands, proves nothing here.
// The train's line (train.go) proves its tree when it holds every owed tier; the first one in vs
// ends the old forms, so after it only a train line proves.
func ProvenTree(vs []Verdict, tree string) (Verdict, bool) {
	tree = strings.ToLower(strings.TrimSpace(tree))
	var proof Verdict
	var found bool
	// the first train line ends the old forms: a proof in either, after it, proves nothing
	cut := len(vs)
	for i, v := range vs {
		if trainShaped(v.Note) {
			cut = i
			break
		}
	}
	for i, v := range vs {
		switch {
		case v.Verdict == Failed && mentions(treeMention, v.Note, tree, nil):
			return Verdict{}, false
		case v.Verdict == Proven && trainHash(v.Note, tree) != "":
			proof, found = v, true
		case v.Verdict == Proven && i < cut && (mentions(verifyRun, v.Note, tree, verifyUndone) || mentions(linuxRun, v.Note, tree, linuxUndone)):
			proof, found = v, true
		}
	}
	return proof, found
}

// ProvedHash is the hash v's note names tree by in a form that proves it (the train's line,
// train.go, "tree <hash>: make verify", or the Linux box's five commands), seven to forty hex; "" when the note proves no
// such tree.
func ProvedHash(v Verdict, tree string) string {
	tree = strings.ToLower(strings.TrimSpace(tree))
	if h := trainHash(v.Note, tree); h != "" {
		return h
	}
	if h := named(verifyRun, v.Note, tree, verifyUndone); h != "" {
		return h
	}
	return named(linuxRun, v.Note, tree, linuxUndone)
}

// mentions is whether re matches in note with a hash that tree and it share a prefix of, and
// refuse, if given, does not refuse the note after the match.
func mentions(re *regexp.Regexp, note, tree string, refuse func(rest string) bool) bool {
	return named(re, note, tree, refuse) != ""
}

// named is the hash of mentions' match, "" for none.
func named(re *regexp.Regexp, note, tree string, refuse func(rest string) bool) string {
	if len(tree) < 7 {
		return ""
	}
	for _, ix := range re.FindAllStringSubmatchIndex(note, -1) {
		hash := note[ix[2]:ix[3]]
		// a prefix either way: the note may name seven characters of the hash asked for, or
		// the hash asked for may be seven characters of the note's
		if !strings.HasPrefix(tree, hash) && !strings.HasPrefix(hash, tree) {
			continue
		}
		if refuse != nil && refuse(note[ix[1]:]) {
			continue
		}
		return hash
	}
	return ""
}
