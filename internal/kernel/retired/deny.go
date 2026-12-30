package retired

import (
	"regexp"
	"slices"
	"strings"
	"sync"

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
	// skeinWord is skein as a rule's own word, and applied its --apply, alone or
	// with a value or a * on it.
	skeinWord = regexp.MustCompile(`(?i)(?:^|[^\w.-])skein(?:\.exe)?["']?[ \t*]`)
	applied   = regexp.MustCompile(`[ \t]*(\*?)[ \t]*--apply(?:=\w*)?(\*?)`)
	// programEnd is what a rule may write of the program after its name.
	programEnd = regexp.MustCompile(`(?i)^(?:\.exe)?["']?`)
	// ownProgram is what a rule has up to its program where that can be skein
	// alone: variables with their values, then a path or a quote.
	ownProgram = regexp.MustCompile(`^(?:\w+=[^\s*]*[ \t]+)*["']?[^\s*"']*["']?$`)
	// shells are the tools whose rules are command lines: any other's hold
	// files, addresses or names.
	shells = []string{"Bash", "PowerShell"} //nolint:gochecknoglobals // read only
)

// ProgramEnd ends the name of a Windows program's file. A guard takes it off a
// line's program on every system, since a Linux under WSL runs such a file too.
const ProgramEnd = ".exe"

// jobMark is what stands before a job's own command, whose flags are its own.
const jobMark = " -- "

// flagsHere is any flags, as a rule has them between two words.
const flagsHere = "-" + star

// Denied is the rules that deny under its 0.6 names what rule, a deny rule as
// "Bash(skein stop*)", denies under names 0.6 retires, in the table's order:
// "Bash(skein agent stop*)" and "Bash(skein fleet stop*)". It is empty for a
// rule that names nothing retired, or that covers the new names as it is. It
// is for a deny alone: an allow rule given a new name is a right nobody gave.
func Denied(rule string) []string {
	return slices.Clone(keptDenied.of(rule, func() []string { return denied(rule) }))
}

func denied(rule string) []string {
	tool, body, ok := ruleBody(rule)
	if !ok {
		return nil
	}
	found := []string{envNow(body)}
	for _, b := range bothWays(body, unapplied(body)) {
		for _, l := range typed(b) {
			found = append(found, l.now(chars, l.tail))
			found = append(found, l.renamed(chars)...)
		}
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
	return slices.Clone(keptWords.of(pattern, func() []string { return deniedWords(pattern) }))
}

// bothWays is a rule's text, and bare, the same without --apply, where that
// is another text.
func bothWays(text, bare string) []string {
	if bare == text {
		return []string{text}
	}
	return []string{text, bare}
}

// unapplied is body without the --apply of skein's own lines. A deny of
// "skein agent stop * --apply*" was written to stop the stop, which is typed
// without the flag now, so it has to hold the bare line: its preview too, since
// a rule can't say what a line does not hold.
func unapplied(body string) string {
	at := skeinWord.FindStringIndex(body)
	if at == nil {
		return body
	}
	line, job, runs := strings.Cut(body[at[1]:], jobMark)
	line = stars.ReplaceAllString(applied.ReplaceAllString(line, "$1$2"), star)
	if runs {
		line += jobMark + job
	}
	return body[:at[1]] + line
}

// unappliedWords is unapplied for a pattern the gate reads word by word: a word
// --apply* held any words after it too.
func unappliedWords(pattern string) string {
	at := skeinWord.FindStringIndex(pattern)
	if at == nil {
		return pattern
	}
	line, job, runs := strings.Cut(pattern[at[1]:], jobMark)
	var out []string
	for _, w := range strings.Fields(line) {
		switch flag := strings.Trim(w, star); {
		case flag != Apply && !strings.HasPrefix(flag, Apply+"="):
			out = append(out, w)
		case flag != w && (len(out) == 0 || out[len(out)-1] != star):
			out = append(out, star)
		}
	}
	bare := pattern[:at[1]] + strings.Join(out, " ")
	if runs {
		bare += jobMark + job
	}
	if strings.Join(strings.Fields(bare), " ") == strings.Join(strings.Fields(pattern), " ") {
		return pattern
	}
	return bare
}

func deniedWords(pattern string) []string {
	var found []string
	for _, p := range bothWays(pattern, unappliedWords(pattern)) {
		found = append(found, wordsNow(p)...)
	}
	return words.fewest(pattern, found)
}

// wordsNow is what a pattern the gate reads denies under the 0.6 names.
func wordsNow(pattern string) []string {
	p := strings.Fields(pattern)
	if len(p) == 0 {
		return nil
	}
	var lines []line
	for i, w := range p {
		program := w[strings.LastIndexAny(w, `/\`)+1:]
		program = strings.TrimSuffix(strings.ToLower(strings.Trim(program, `"'`)), ProgramEnd)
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
	found := []string{envNow(pattern)}
	for _, l := range lines {
		found = append(found, l.now(words, l.tail))
		found = append(found, l.renamed(words)...)
	}
	return found
}

// Replaces is whether now, what Denied says of rule, holds all that rule
// holds today, so that now may be written in its place. It is false for a
// rule that another program's line can match, as "Bash(* --project prod*)",
// for one that names a 0.6 command too, as "Bash(skein *stop*)", for one that
// can hold a job, whose own command may take the old flag, and for one
// on a list that a noun alone gives now: the hook holds that list with any
// flags by the rule as it was written (Listed).
func Replaces(rule string, now []string) bool {
	return keptReplaces.of(listKey(slices.Concat([]string{rule}, now)...), func() bool { return replaces(rule, now) })
}

func replaces(rule string, now []string) bool {
	_, body, ok := ruleBody(rule)
	lines := typed(body)
	if !ok || len(lines) == 0 {
		return false
	}
	for _, l := range lines {
		if l.tail[0] != " " || !ownProgram.MatchString(chars.join(l.head)) || l.lists() || len(l.commands(chars, []string{names.Job})) > 0 {
			return false
		}
		for _, c := range current() {
			for _, p := range l.commands(chars, strings.Fields(c)) {
				is := l.now(chars, slices.Concat(p.before, chars.cut(strings.Fields(c)...), p.rest))
				if !Covered(rule, now, is) {
					return false
				}
			}
		}
	}
	return true
}

// Covered is whether one of by, rules on the tool rule is on, matches every
// line body does, a rule's inside.
func Covered(rule string, by []string, body string) bool {
	tool, _, _ := ruleBody(rule)
	return slices.ContainsFunc(by, func(b string) bool {
		t, held, ok := ruleBody(b)
		return ok && t == tool && chars.covers(held, body)
	})
}

// Missing is, for each of rules, one list's denies, what Denied says of it
// that no rule of the list holds. A rule that another of them says is the new
// form of that one, and says nothing itself: once a list has what its old
// rules said, nothing is missing.
func Missing(rules []string) [][]string {
	return cloned(keptMissing.of(listKey(rules...), func() [][]string { return missing(rules) }))
}

func missing(rules []string) [][]string {
	out := make([][]string, len(rules))
	said := map[string]int{}
	for i, r := range rules {
		out[i] = Denied(r)
		for _, now := range out[i] {
			if _, ok := said[now]; !ok {
				said[now] = i
			}
		}
	}
	// each rule's inside by its tool, read once for the whole list
	bodies := map[string][]string{}
	for _, r := range rules {
		if tool, body, ok := ruleBody(r); ok {
			bodies[tool] = append(bodies[tool], body)
		}
	}
	for i, r := range rules {
		if by, ok := said[r]; ok && by != i {
			out[i] = nil
			continue
		}
		out[i] = slices.DeleteFunc(out[i], func(now string) bool {
			tool, body, _ := ruleBody(now)
			return slices.ContainsFunc(bodies[tool], func(held string) bool { return chars.covers(held, body) })
		})
	}
	return out
}

// current is every command 0.6 has, a noun's own list among them, made once.
var current = sync.OnceValue(func() []string { //nolint:gochecknoglobals // read only
	return append(names.Commands(), names.Team+" "+names.List, names.Agent+" "+names.List, names.Kind+" "+names.List)
})

// ruleBody is the tool a rule is on and what is in its brackets, the
// harness's other way to write a prefix, "stop:*", as "stop*".
func ruleBody(rule string) (tool, body string, ok bool) {
	m := ruleShape.FindStringSubmatch(rule)
	if m == nil || !slices.Contains(shells, m[1]) {
		return "", "", false
	}
	body = strings.TrimSpace(m[2])
	if p, cut := strings.CutSuffix(body, ":*"); cut {
		body = p + star
	}
	return m[1], stars.ReplaceAllString(body, star), true
}

// envNow is text with skein's variables under their 0.6 names. They are
// skein's own words, so they are renamed wherever they stand.
func envNow(text string) string {
	for _, r := range rows {
		if r.Kind == Env {
			text = strings.ReplaceAll(text, r.Old, r.New)
		}
	}
	return text
}

// today is text, what follows skein in a rule, with the flag any command
// took under its 0.6 name, up to where another program could start.
func today(text string) string {
	own, others := text, ""
	if i := strings.IndexAny(text, separators); i >= 0 {
		own, others = text[:i], text[i:]
	}
	if strings.Contains(own, projectFlag) {
		own = oldFlag.ReplaceAllString(own, "${1}"+fleetFlag+"${2}")
	}
	return envNow(own + others)
}

// A line is a rule's pattern cut where it types skein: the program, and all
// that comes after it. anyProgram is that the rule does not say skein there:
// a * of it can stand for skein as for any program.
type line struct {
	head, tail []string
	anyProgram bool
}

// now is l with tail after its program, under the 0.6 names of the flag and
// the variables any command takes. A flag before the program is another's.
func (l line) now(r reader, tail []string) string {
	sep := ""
	if r.words && len(tail) > 0 {
		sep = " "
	}
	return envNow(r.join(l.head)) + sep + today(r.join(tail))
}

// lists is whether l runs an old command that is a noun alone now.
func (l line) lists() bool {
	return slices.ContainsFunc(rows, func(row Name) bool {
		return row.Kind == Command && (isNoun(row.New) || isNoun(row.Also)) && len(l.commands(chars, strings.Fields(row.Old))) > 0
	})
}

// isNoun is whether to, a 0.6 form, is a noun with no verb.
func isNoun(to string) bool { return to == names.Agent || to == names.Fleet }

// typed is each place body types skein, or could: where the name stands, at its
// start for a rule that opens with a * and names no program after it, and at a
// * behind a ; of the rule's own, where another command starts.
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
	if len(out) == 0 && len(p) > 0 && p[0] != star { // a * within the name
		out = programAt(p, p[:0], tool, 0)
	}
	named, behind := len(out) > 0, false
	for at, c := range p {
		behind = behind || strings.Contains(separators, c)
		if c != star || !behind && (named || at > 0) {
			continue
		}
		for _, l := range programAt(p, p[:at+1], tool, at) {
			l.anyProgram = true
			out = append(out, l)
		}
	}
	return out
}

// separators end one command and start the next.
const separators = ";&|"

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
// flags alone. A word that ends what stands before it, and makes a 0.6
// command with it, is that command's noun and no flag's value: "engine stop"
// in "skein *engine stop*" is not the old "stop".
func (l line) commands(r reader, said []string) []place {
	return slices.DeleteFunc(r.places(l.tail, r.cut(said...)), func(p place) bool {
		before := strings.Fields(r.join(p.before))
		if len(before) == 0 {
			return false
		}
		last := before[len(before)-1]
		noun := last[strings.LastIndex(last, star)+1:]
		if noun != "" && slices.Contains(current(), noun+" "+strings.Join(said, " ")) {
			return true
		}
		return before[0][0] != '-' && before[0][0] != '*' || last == projectFlag || last == fleetFlag
	})
}

// ownText is whether what stands before the command at p is flags alone, and
// whether the rule's own text says a part of that command. Behind a ; it is
// another program's.
func (l line) ownText(r reader, p place) (flags, said bool) {
	before := r.join(p.before)
	if strings.ContainsAny(before, separators) {
		return false, false
	}
	flag := false
	for w := range strings.FieldsSeq(strings.ReplaceAll(before, star, " ")) {
		if w[0] != '-' && !flag {
			return false, false
		}
		flag = w[0] == '-'
	}
	return true, says(l.tail, p)
}

// says is whether p's words are said by text of the pattern they were found in,
// and not by a * alone.
func says(pattern []string, p place) bool {
	from, to := len(p.before), len(pattern)-len(p.rest)
	return from < to && slices.ContainsFunc(pattern[from:to], func(w string) bool { return w != star && w != " " })
}

// moves is whether row's new form puts the name the old one gave behind a
// flag or before one, so that what a rule says around it stands elsewhere.
func (n Name) moves() bool {
	old, now := formOf(n.Old), formOf(n.New)
	return old.named && now.flag != ""
}

// renamed is each 0.6 form of the old commands l runs. A rule for any program,
// as "*python3 *", gains the form only where its own text says the command or
// the command's flag, or where the new form moves what it says: its * can stand
// for an old command whole, and then it holds what follows as it is written.
func (l line) renamed(r reader) []string {
	var out []string
	for _, row := range rows {
		if row.Kind != Command && (row.Kind != Flag || strings.HasPrefix(row.Old, "-")) {
			continue
		}
		for _, p := range l.commands(r, formOf(row.Old).words) {
			out = append(out, l.renamedAt(r, row, p)...)
		}
	}
	return out
}

// renamedAt is renamed for row's old command where l runs it, at p.
func (l line) renamedAt(r reader, row Name, p place) []string {
	flags, said := l.ownText(r, p)
	if l.anyProgram && !flags {
		return nil
	}
	old := formOf(row.Old)
	gap := l.gap(r, p, old.words)
	if l.anyProgram && !said || slices.Equal(old.words, formOf(row.New).words) { // the latter is the same command, its flag renamed
		gap = nil
	}
	var out []string
	for _, h := range old.held(r, p.rest) {
		if l.anyProgram && !said && !h.said && !row.moves() {
			continue
		}
		for _, to := range h.forms(r, row) {
			out = append(out, l.asked(r, p.before, h.under(r, to), gap, to)...)
		}
	}
	return out
}

// gap is the flags l lets stand before the last word of old, the command at
// p, or before all of it: nil for none.
func (l line) gap(r reader, p place, old []string) []string {
	if gap := r.gap(p.before); gap != nil {
		return gap
	}
	last := len(old) - 1
	if last == 0 || len(l.commands(r, slices.Insert(slices.Clone(old), last, anyFlag))) == 0 {
		return nil
	}
	return r.cut(flagsHere)
}

// placed is l with now for its command behind before, and again with gap,
// where there is one, between now's noun and its verb.
func (l line) placed(r reader, before, now, gap []string) []string {
	out := []string{l.now(r, r.behind(before, now))}
	switch {
	case gap == nil:
		return out
	case strings.HasPrefix(strings.TrimSpace(r.join(before)), "-"): // its own flags, moved
		return append(out, l.now(r, r.within(now, gap)))
	}
	return append(out, l.now(r, r.behind(before, r.within(now, gap))))
}

// asked is l with each of nows, a rule's ways to ask for the 0.6 form to. A
// noun alone has no verb for a flag to stand before.
func (l line) asked(r reader, before []string, nows [][]string, gap []string, to string) []string {
	if isNoun(to) {
		gap = nil
	}
	var out []string
	for _, now := range nows {
		out = append(out, l.placed(r, before, now, gap)...)
	}
	return out
}

// forms is the 0.6 forms of row that h is asked under.
func (h held) forms(r reader, row Name) []string {
	// where the old name was an agent's command and the fleet's, a rule on one
	// agent is none on the whole fleet
	if h.oneAgent(r) && strings.HasPrefix(row.Also, fleetNoun) {
		return []string{row.New}
	}
	return []string{row.New, row.Also}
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
	said         bool // the rule's own text says the flag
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
		out := []held{h}
		if at, ok := r.nameEnd(rest); ok && f.named {
			out = append(out, held{named: true, name: rest[:at], rest: rest[at:]})
		}
		return out
	}
	var out []held
	for _, p := range r.places(h.rest, r.cut(f.flag)) {
		said := says(h.rest, p)
		if len(p.rest) > 0 && p.rest[0] == "=" {
			p.rest = []string{star} // the flag's value, which goes with it
		}
		out = append(out, held{named: h.named, name: h.name, flagged: true, said: said, before: p.before, rest: p.rest})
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
