package guard

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
)

// An Action is what a guard refused, as its repeats are counted:
// two refusals of `git push origin main` and `git push --force origin main`
// are one action to a person, and so they are one here. It is a small
// value, and later rows store its Digest, so its fields and its form do not
// change without ActionForm changing with them:
//
//   - Rule is the rule key the guard matched: a pattern such as
//     "git push *", a tag, or the guard's own name.
//   - Target is the call's target as the guard reads it (domain/gate), not
//     the raw line, which stays out of the record: for a push, the remote
//     and the branches it updates, sorted; for any other command, its words
//     with every option taken out and each volatile word (a temp folder's
//     path, a number or a time, an id) put as a placeholder; for a path, the
//     path cleaned, a temp folder's put the same way.
//   - Unread is a target that could not be read, a line no shell reads.
//     It digests as unread under its rule, never as an empty target that
//     matches another (R9).
type Action struct {
	Rule   string
	Target string
	Unread bool
}

// ActionForm is the Digest's form: a change to what an Action holds or how
// a target is made is a new form, so a stored digest never matches one made
// another way.
const ActionForm = "action/2"

// pushTarget opens a push's Target, and upstream stands for a push that
// names no remote.
const (
	pushTarget = "git push"
	upstream   = "(upstream)"
)

// The placeholders a volatile word becomes in a Target.
const (
	tmpWord = "<tmp>"
	numWord = "<n>"
	idWord  = "<id>"
)

// Digest is a's identity, the first 16 hex digits of the SHA-256 of
// ActionForm, Rule and Target, or Rule and an unread mark, each line apart.
func (a Action) Digest() string {
	target := "target " + a.Target
	if a.Unread {
		target = "unread"
	}
	sum := sha256.Sum256([]byte(ActionForm + "\n" + a.Rule + "\n" + target))
	return hex.EncodeToString(sum[:])[:16]
}

// Temp is whether a path is below a temp folder of this machine, whose paths
// are a run's own: what is under one names nothing a repeat would name again.
// It is go-files' appdirs.TempRoots().Holds, handed in, since that reads the
// disk and a rule here reads none.
type Temp func(path string) bool

// LineAction is the action a Bash line is under rule: the target of its
// first command rule matches, as domain/gate reads the line, or of
// every command it runs, in order, where rule is no pattern a command
// matches (a guard's own name). A line that can't be read, or runs no
// command, is unread.
func LineAction(rule, line string, temp Temp) Action {
	cmds, err := gate.Judged(line)
	if err != nil || len(cmds) == 0 {
		return Action{Rule: rule, Unread: true}
	}
	for _, c := range cmds {
		if gate.Match(rule, c) {
			return Action{Rule: rule, Target: commandTarget(c, temp)}
		}
	}
	targets := make([]string, len(cmds))
	for i, c := range cmds {
		targets[i] = commandTarget(c, temp)
	}
	return Action{Rule: rule, Target: strings.Join(targets, " ; ")}
}

// PathAction is the action a call on a file is under rule: its path
// cleaned, a temp folder's put as a placeholder. An empty path is unread.
func PathAction(rule, p string, temp Temp) Action {
	if p == "" {
		return Action{Rule: rule, Unread: true}
	}
	return Action{Rule: rule, Target: volatile(path.Clean(p), temp)}
}

// commandTarget is one command's target: a push's remote and branches, or
// its words with options out and volatile words as placeholders.
func commandTarget(words []string, temp Temp) string {
	if pushes, ok := gate.Pushes(words); ok {
		dsts := make([]string, 0, len(pushes))
		for _, p := range pushes {
			dsts = append(dsts, p.Dst)
		}
		slices.Sort(dsts)
		return strings.Join(append([]string{pushTarget, cmp.Or(gate.PushRemote(words), upstream)}, slices.Compact(dsts)...), " ")
	}
	out := make([]string, 0, len(words))
	for i, w := range words {
		if i > 0 && strings.HasPrefix(w, "-") {
			continue
		}
		if i == 0 {
			w = path.Base(w)
		}
		out = append(out, volatile(w, temp))
	}
	return strings.Join(out, " ")
}

// numLike is a number, a date or a time: digits with the separators a time
// is written with.
var numLike = regexp.MustCompile(`^[0-9][0-9:.TZ+-]*$`)

// idLike is an id: a UUID, or seven or more hex digits that hold a digit.
var idLike = regexp.MustCompile(`^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|[0-9a-fA-F]*[0-9][0-9a-fA-F]*)$`)

// volatile is w, or its placeholder where it is a temp folder's path, a
// number or a time, or an id.
func volatile(w string, temp Temp) string {
	switch {
	case temp(w):
		return tmpWord
	case numLike.MatchString(w):
		return numWord
	case len(w) >= 7 && idLike.MatchString(w):
		return idWord
	}
	return w
}
