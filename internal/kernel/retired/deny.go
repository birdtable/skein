package retired

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A rule names a command as it was typed when the rule was written. The
// harness matches the text, so a deny of "skein stop" stops nothing once the
// command is "skein agent stop". Denied is what the rule has to say as well.
//
// Each old command is read through the rule as its reader would read it, and
// what the rule still asks for after it is put behind the new one. So a *
// anywhere in the rule holds under the new name whatever it held under the
// old, which looking for the old words in the rule would miss.

const (
	fleetFlag   = "--fleet"
	projectFlag = "--project"
)

var (
	ruleShape = regexp.MustCompile(`^\s*(\w+)\((.*)\)\s*$`)
	stars     = regexp.MustCompile(`\*\*+`)
	spaces    = regexp.MustCompile(`[ \t]+`)
	// oldFlag is the flag any command took, as a word of a rule.
	oldFlag = regexp.MustCompile(`(^|[\s*"'])` + projectFlag + `($|[\s=*"'])`)
	// programEnd is what a rule may write of the program after its name.
	programEnd = regexp.MustCompile(`(?i)^(?:\.exe)?["']?`)
)

// Denied is the rules that deny under its 0.6 names what rule, a deny rule as
// "Bash(skein stop*)", denies under names 0.6 retires, in the table's order:
// "Bash(skein agent stop*)" and "Bash(skein fleet stop*)". It is empty for a
// rule that names nothing retired, or that covers the new names as it is. It
// is for a deny alone: an allow rule given a new name is a right nobody gave.
func Denied(rule string) []string {
	tool, body, ok := ruleBody(rule)
	if !ok {
		return nil
	}
	found := []string{today(body)}
	for _, l := range typed(body) {
		found = append(found, l.renamed(chars)...)
	}
	out := chars.fewest(body, found)
	for i, o := range out {
		out[i] = tool + "(" + o + ")"
	}
	return out
}

// DeniedWords is Denied for a pattern the gate reads, "skein stop *": word by
// word, where a * alone is any number of words and one within a word stays in
// that word.
func DeniedWords(pattern string) []string {
	p := strings.Fields(pattern)
	if len(p) == 0 {
		return nil
	}
	var lines []line
	for i, w := range p {
		program := w[strings.LastIndexAny(w, `/\`)+1:]
		program = strings.TrimSuffix(strings.ToLower(strings.Trim(program, `"'`)), ".exe")
		if w != star && words.holds(program, names.Tool) {
			lines = append(lines, line{head: p[:i+1], tail: p[i+1:]})
		}
		if w != star { // what follows the program is its own
			break
		}
	}
	if len(lines) == 0 && p[0] == star {
		lines = []line{{head: []string{star, names.Tool}, tail: p}}
	}
	found := []string{today(pattern)}
	for _, l := range lines {
		found = append(found, l.renamed(words)...)
	}
	return words.fewest(pattern, found)
}

// Replaces is whether now, what Denied says of rule, holds all that rule
// holds today, so that now may be written in its place. It is false for a
// rule that names a 0.6 command too, as "Bash(skein *stop*)".
func Replaces(rule string, now []string) bool {
	_, body, ok := ruleBody(rule)
	if !ok {
		return false
	}
	held := make([]string, 0, len(now))
	for _, n := range now {
		_, b, _ := ruleBody(n)
		held = append(held, b)
	}
	for _, l := range typed(body) {
		for _, c := range current() {
			for _, p := range l.commands(chars, strings.Fields(c)) {
				is := today(chars.join(l.head, p.before, chars.cut(strings.Fields(c)...), p.rest))
				if !slices.ContainsFunc(held, func(h string) bool { return chars.covers(h, is) }) {
					return false
				}
			}
		}
	}
	return true
}

// current is every command 0.6 has, a noun's own list among them.
func current() []string {
	return append(names.Commands(), names.Team+" "+names.List, names.Agent+" "+names.List, names.Kind+" "+names.List)
}

// ruleBody is the tool a rule is on and what is in its brackets, the
// harness's other way to write a prefix, "stop:*", as "stop*".
func ruleBody(rule string) (tool, body string, ok bool) {
	m := ruleShape.FindStringSubmatch(rule)
	if m == nil {
		return "", "", false
	}
	body = strings.TrimSpace(m[2])
	if p, cut := strings.CutSuffix(body, ":*"); cut {
		body = p + star
	}
	return m[1], stars.ReplaceAllString(body, star), true
}

// today is text with the flag and the variables any command took under
// their 0.6 names.
func today(text string) string {
	for _, r := range rows {
		if r.Kind == Env {
			text = strings.ReplaceAll(text, r.Old, r.New)
		}
	}
	if !strings.Contains(text, projectFlag) {
		return text
	}
	return oldFlag.ReplaceAllString(text, "${1}"+fleetFlag+"${2}")
}

// A line is a rule's pattern cut where it types skein: the program, and all
// that comes after it.
type line struct{ head, tail []string }

// typed is each place body types skein, or could: where the name stands, and
// at its start for a rule that opens with a * and names no program after it.
func typed(body string) []line {
	p := strings.Split(spaces.ReplaceAllString(body, " "), "")
	tool := strings.Split(names.Tool, "")
	var out []line
	for at := range p {
		own := p[at:min(at+len(tool), len(p))]
		if (at == 0 || !inWord(p[at-1])) && slices.EqualFunc(own, tool, strings.EqualFold) {
			out = append(out, programAt(p, p[:at], own, at)...)
		}
	}
	if len(out) > 0 || len(p) == 0 {
		return out
	}
	// a * within the name, or before it
	before := p[:0]
	if p[0] == star {
		before = p[:1]
	}
	return programAt(p, before, tool, 0)
}

// programAt is each line p is where it types the program at at, before being
// what stands in front of it and name how the rule writes it.
func programAt(p, before, name []string, at int) []line {
	fold := reader{fold: true}
	var out []line
	for _, rest := range fold.after(p, at, strings.Split(names.Tool, "")) {
		// .exe and a closing quote are the program's, not a command's
		end := len(programEnd.FindString(strings.Join(rest, "")))
		if tail := rest[end:]; len(tail) > 0 && (tail[0] == " " || tail[0] == star) {
			out = append(out, line{head: slices.Concat(before, name, rest[:end]), tail: tail})
		}
	}
	return out
}

// commands is each place l's tail runs the command said: first, or after
// flags alone.
func (l line) commands(r reader, said []string) []place {
	return slices.DeleteFunc(r.places(l.tail, r.cut(said...)), func(p place) bool {
		before := strings.Fields(r.join(p.before))
		if len(before) == 0 {
			return false
		}
		last := before[len(before)-1]
		return before[0][0] != '-' && before[0][0] != '*' || last == projectFlag || last == fleetFlag
	})
}

// renamed is each 0.6 form of the old commands l runs.
func (l line) renamed(r reader) []string {
	var out []string
	for _, row := range rows {
		if row.Kind != Command && (row.Kind != Flag || strings.HasPrefix(row.Old, "-")) {
			continue
		}
		old := formOf(row.Old)
		for _, p := range l.commands(r, old.words) {
			for _, h := range old.held(r, p.rest) {
				for _, now := range h.forms(r, row) {
					out = append(out, today(r.join(l.head, r.behind(p.before, now))))
				}
			}
		}
	}
	return out
}

// forms is h under each 0.6 form of row.
func (h held) forms(r reader, row Name) [][]string {
	out := h.under(r, row.New)
	// where the old name was an agent's command and the fleet's, a rule on one
	// agent is none on the whole fleet
	if h.oneAgent(r) && strings.HasPrefix(row.Also, fleetNoun) {
		return out
	}
	return append(out, h.under(r, row.Also)...)
}

// oneAgent is whether what h holds starts with one agent's name.
func (h held) oneAgent(r reader) bool {
	return r.oneThing(slices.Concat(h.before, h.rest))
}

// A form is a command as the table writes it: its words, whether one of them
// is a name in angle brackets, and the flag it ends in, "" for none.
type form struct {
	words []string
	named bool
	flag  string
}

func formOf(s string) form {
	var f form
	for w := range strings.FieldsSeq(s) {
		switch {
		case strings.HasPrefix(w, "<"):
			f.named = true
		case strings.HasPrefix(w, "-"):
			f.flag = w
		default:
			f.words = append(f.words, w)
		}
	}
	return f
}

// held is what a rule asks for past an old command: the name it gave, what
// stands before the command's flag, and the rest.
type held struct {
	named        bool
	name         []string
	flagged      bool
	before, rest []string
}

// held is each way rest, what a rule asks for past f's words, holds the name
// and the flag f has.
func (f form) held(r reader, rest []string) []held {
	h := held{named: f.named, rest: rest}
	if f.named {
		var ok bool
		if h.name, h.rest, ok = r.name(rest); !ok || slices.Contains(current(), strings.Join(f.words, " ")+" "+strings.TrimSpace(r.join(h.name))) && !r.opens(h.rest) {
			return nil
		}
	}
	if f.flag == "" {
		return []held{h}
	}
	var out []held
	for _, p := range r.places(h.rest, r.cut(f.flag)) {
		if len(p.rest) > 0 && p.rest[0] == "=" {
			p.rest = []string{star} // the flag's value, which goes with it
		}
		out = append(out, held{named: h.named, name: h.name, flagged: true, before: p.before, rest: p.rest})
	}
	return out
}

// under is h asked of to, a 0.6 form, "" for none.
func (h held) under(r reader, to string) [][]string {
	if to == "" {
		return nil
	}
	now := formOf(to)
	base := r.cut(now.words...)
	if h.named && !now.named {
		return h.anywhere(r, base)
	}
	base = slices.Concat(base, h.name)
	rest := slices.Concat(h.before, h.rest)
	switch {
	case now.flag == "" && len(now.words) == 1:
		return r.noun(base, rest)
	case now.flag == "":
		return [][]string{slices.Concat(base, rest)}
	case h.flagged:
		var out [][]string
		for _, b := range r.apart(h.before) {
			out = append(out, slices.Concat(base, b, r.cut(now.flag), h.rest))
		}
		return out
	}
	after := r.apart(rest)
	if h.named { // a * glued to the name is the name's
		after = [][]string{rest}
	}
	return flagAnywhere(r, base, after, r.cut(now.flag))
}

// anywhere is h under base, a form that takes the name in another place: what
// stood before the flag and after it in either order, and every line of base
// for a rule that gave the name.
func (h held) anywhere(r reader, base []string) [][]string {
	all := []string{star}
	if strings.TrimSpace(r.join(h.name)) != "" {
		return [][]string{slices.Concat(base, all)}
	}
	return [][]string{
		slices.Concat(base, all, h.before, all, h.rest, all),
		slices.Concat(base, all, h.rest, all, h.before, all),
	}
}

// flagAnywhere is base and each of after with flag in each place it may stand:
// the old command was the flag, so the rule never said where.
func flagAnywhere(r reader, base []string, after [][]string, flag []string) [][]string {
	var out [][]string
	for _, p := range after {
		if r.words || len(p) == 0 || p[0] == " " {
			out = append(out, slices.Concat(base, flag, p))
		}
		for i, w := range p {
			if w == star {
				out = append(out, slices.Concat(base, p[:i+1], flag, p[i:]))
			}
		}
		if len(p) > 0 {
			out = append(out, slices.Concat(base, p, flag))
		}
	}
	return out
}
