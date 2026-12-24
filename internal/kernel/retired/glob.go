package retired

import (
	"path"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// star is any run of what a pattern's reader reads.
const star = "*"

// A reader is how a rule's pattern is matched, and so the pieces it is cut
// into: characters, as the harness matches a rule, or words, as the gate
// does. fold takes a letter in either case.
type reader struct{ words, fold bool }

var (
	chars = reader{}            //nolint:gochecknoglobals // read only
	words = reader{words: true} //nolint:gochecknoglobals // read only
)

// cut is ws as a line has them after a program.
func (r reader) cut(ws ...string) []string {
	if r.words {
		return ws
	}
	return strings.Split(" "+strings.Join(ws, " "), "")
}

// join is parts as one pattern's text, a run of * as one.
func (r reader) join(parts ...[]string) string {
	all := slices.Concat(parts...)
	all = slices.CompactFunc(all, func(a, b string) bool { return a == star && b == star })
	if r.words {
		return strings.Join(all, " ")
	}
	return strings.Join(all, "")
}

// behind is now, a command, after before. A * that follows a space stands for
// the space before the command too, so one rule holds it with flags and without.
func (r reader) behind(before, now []string) []string {
	if n := len(before); !r.words && n > 1 && before[n-1] == star && before[n-2] == " " {
		now = now[1:]
	}
	return slices.Concat(before, now)
}

// holds is whether p, one piece of a pattern, matches w.
func (r reader) holds(p, w string) bool {
	switch {
	case r.words:
		ok, err := path.Match(p, w)
		return err == nil && ok
	case r.fold:
		return strings.EqualFold(p, w)
	}
	return p == w
}

// after is what is left of p, from its piece at on, once it has matched all
// of said: one for each way it can.
func (r reader) after(p []string, at int, said []string) [][]string {
	on := make([]bool, len(p)+1)
	on[at] = true
	pass := func(on []bool) { // a * may stand for nothing
		for i, w := range p {
			on[i+1] = on[i+1] || on[i] && w == star
		}
	}
	pass(on)
	for _, w := range said {
		next, held := make([]bool, len(p)+1), false
		for i, was := range on[:len(p)] {
			switch {
			case !was:
			case p[i] == star:
				next[i], held = true, true
			case r.holds(p[i], w):
				next[i+1], held = true, true
			}
		}
		if !held {
			return nil
		}
		pass(next)
		on = next
	}
	var out [][]string
	for i, is := range on {
		if is && (i == 0 || !on[i-1] || p[i-1] != star) { // what follows a * is among what the * leaves
			out = append(out, p[i:])
		}
	}
	return out
}

// A place is where a pattern holds some words: what of it stands before
// them, and what after.
type place struct{ before, rest []string }

// places is each place p holds said, as whole words.
func (r reader) places(p, said []string) []place {
	var out []place
	for at, w := range p {
		if w != star && !r.holds(w, said[0]) {
			continue
		}
		before := p[:at]
		if w == star {
			before = p[:at+1]
		}
		for _, rest := range r.after(p, at, said) {
			if r.words || len(rest) == 0 || !inWord(rest[0]) {
				out = append(out, place{before: before, rest: rest})
			}
		}
	}
	return out
}

// inWord is whether a character is one a command's or a flag's name holds.
func inWord(c string) bool {
	return c == "-" || c == "_" || c == "." || c >= "0" && c <= "9" || c >= "a" && c <= "z" || c >= "A" && c <= "Z"
}

// opens is whether p, what is left of a word's pattern, lets the word go on.
func (r reader) opens(p []string) bool { return !r.words && len(p) > 0 && p[0] == star }

// name takes the one word p starts with, which is no flag, off it. A * there
// stands for any, and is left.
func (r reader) name(p []string) (name, rest []string, ok bool) {
	switch {
	case len(p) == 0:
		return nil, nil, false
	case p[0] == star:
		return nil, p, true
	case r.words:
		return p[:1], p[1:], !strings.HasPrefix(p[0], "-")
	}
	end := 1
	for end < len(p) && p[end] != " " && p[end] != star {
		end++
	}
	if end == 1 && (len(p) == 1 || p[1] != star) || end > 1 && p[1] == "-" {
		return nil, nil, false
	}
	return p[:end], p[end:], true
}

// nameEnd is the place in p, which opens on a *, where the rule's own text
// ends a name and goes on with one more word, and flags alone behind that: "*go
// test*" is a name that ends in go, and then test. It is false for none, and
// where the two are a 0.6 command, as "*engine stop".
func (r reader) nameEnd(p []string) (int, bool) {
	if len(p) == 0 || p[0] != star {
		return 0, false
	}
	from, gap := 1, 0 // where the name starts, and what stands between two words
	if !r.words {
		gap = 1
		if len(p) > 1 && p[1] == " " { // the * stands for nothing
			from = 2
		}
	}
	at := r.wordEnd(p, from)
	end := r.wordEnd(p, at+gap)
	if at == from || end <= at+gap || strings.HasPrefix(p[from], "-") || strings.HasPrefix(p[at+gap], "-") || gap == 1 && p[at] != " " {
		return 0, false
	}
	if next := end + gap; next < len(p) && p[end] != star && p[next] != star && !strings.HasPrefix(p[next], "-") {
		return 0, false
	}
	said := strings.TrimSpace(r.join(p[from:end]))
	return at, !strings.ContainsAny(said, separators) && !slices.Contains(current(), said)
}

// wordEnd is where the word that starts at from in p ends, from itself where a
// * or nothing stands there.
func (r reader) wordEnd(p []string, from int) int {
	at := from
	for at < len(p) && p[at] != " " && p[at] != star {
		at++
		if r.words {
			break
		}
	}
	return at
}

// oneThing is whether p starts with a word that names one thing.
func (r reader) oneThing(p []string) bool {
	if !r.words {
		if len(p) < 2 || p[0] != " " {
			return false
		}
		p = p[1:]
	}
	return len(p) > 0 && !strings.HasPrefix(p[0], "-") && !strings.HasPrefix(p[0], star)
}

// apart is p behind a command's last word, a * glued to that word as the two
// things it can be there: nothing, and more words.
func (r reader) apart(p []string) [][]string {
	if !r.opens(p) {
		return [][]string{p}
	}
	out := [][]string{append([]string{" "}, p...)}
	if len(p) > 1 && !inWord(p[1]) {
		out = append(out, p[1:])
	} else if len(p) == 1 {
		out = append(out, nil)
	}
	return out
}

// listFlags are the flags a noun's own list is asked for with. A rule can't
// say "any flags and no verb", so each is a rule of its own, and the list
// with any other is the hook's to hold (Listed).
var listFlags = []string{"--json", "--unmanaged"} //nolint:gochecknoglobals // read only

// noun is a noun alone with rest behind it: it lists, and its verbs are other
// commands, so what is held is its list, bare and with the flags rest lets it
// have, and never a verb behind them.
func (r reader) noun(base, rest []string) [][]string {
	out := [][]string{slices.Concat(base, r.cut(names.List), rest)}
	bare := len(rest) == 0 || r.covers(r.join(rest), "")
	if !r.words && len(rest) > 1 && rest[0] == " " && rest[1] == star { // "status *" is "status" too
		bare = bare || r.covers(r.join(rest[1:]), "")
	}
	if bare {
		out = append(out, base)
	}
	for _, f := range listFlags {
		if r.covers(r.join(rest), r.join(r.cut(f))) {
			out = append(out, slices.Concat(base, r.cut(f)))
		}
	}
	// a flag the rule writes out, which its closing * must not run past
	own := rest
	for len(own) > 0 && (own[len(own)-1] == star || own[len(own)-1] == " ") {
		own = own[:len(own)-1]
	}
	if text := strings.TrimSpace(r.join(own)); strings.HasPrefix(text, "-") && !strings.Contains(text, star) {
		out = append(out, slices.Concat(base, own))
	}
	return out
}

// anyFlag is a flag only a * can stand for.
const anyFlag = "--\x01"

// gap is the flags before, what stands between a program and its command,
// lets a line have there, as they stand behind a noun: nil for none.
func (r reader) gap(before []string) []string {
	text := strings.TrimSpace(r.join(before))
	switch {
	case text == "":
		return nil
	case text[0] == '-':
		return before
	}
	return r.cut(flagsHere)
}

// within is now, a command as its noun and its verb, with gap between them.
func (r reader) within(now, gap []string) []string {
	at := 1
	if !r.words {
		at = 1 + slices.Index(now[1:], " ")
		if at == 0 {
			return now
		}
	}
	if r.words && gap[len(gap)-1] != star && strings.Contains(gap[len(gap)-1], star) { // the flag's value
		gap = append(slices.Clone(gap), star)
	}
	return slices.Concat(now[:at], gap, now[at:])
}

// fewest is found with what body, or another of found, covers left out.
func (r reader) fewest(body string, found []string) []string {
	var out []string
	for _, f := range found {
		if r.covers(body, f) || slices.ContainsFunc(out, func(o string) bool { return r.covers(o, f) }) {
			continue
		}
		out = append(slices.DeleteFunc(out, func(o string) bool { return r.covers(f, o) }), f)
	}
	return out
}

// covers is whether pattern matches all that text, another pattern, does.
func (r reader) covers(pattern, text string) bool {
	if r.words {
		return wordsCover(strings.Fields(pattern), strings.Fields(text))
	}
	parts := strings.Split(pattern, star)
	rest, ok := strings.CutPrefix(text, parts[0])
	if !ok || len(parts) == 1 {
		return ok && rest == ""
	}
	for _, p := range parts[1 : len(parts)-1] {
		_, after, found := strings.Cut(rest, p)
		if !found {
			return false
		}
		rest = after
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}

// wordsCover is covers over words: a * of text is any number of them, which
// only a * covers.
func wordsCover(p, text []string) bool {
	switch {
	case len(p) == 0:
		return len(text) == 0
	case p[0] == star:
		return wordsCover(p[1:], text) || len(text) > 0 && wordsCover(p, text[1:])
	case len(text) == 0 || text[0] == star:
		return false
	}
	if ok, err := path.Match(p[0], text[0]); err != nil || !ok {
		return false
	}
	return wordsCover(p[1:], text[1:])
}
