package gate

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
	"mvdan.cc/sh/v3/syntax"
)

// UnreadText is Valued's answer, in a rule's place, for a variable's text that
// the line runs and the gate can't read: what it runs is not known, so it is
// held, never let through.
const UnreadText = "text that can't be read"

// maxScripts bounds how many scripts Valued makes of a line's variables.
const maxScripts = 200

// Valued is the first rule of patterns that a command of line runs from the
// text of a variable the line sets, or UnreadText where that text can't be
// read, and the variable's name; "" for none, and
// for a line that can't be read, which Gated holds itself. A variable's text
// is read where Bash runs it: as a command's program, in what eval, trap or a
// shell is given, and, for the substitutions in it, where Bash does a sum. As
// another word of a command it is that word, and data. A value from a file, a
// program or an earlier call is not in the line: where patterns gate a push and
// Bash runs it as git's subcommand, as a shell's whole script, or, on a line
// that says push, as a program the line fills by read or its like, it is
// UnreadText; any other is not read.
func Valued(patterns []string, line string) (rule, name string) { return valued(patterns, line, false) }

// ValuedAsRead is Valued for rules that fail open: it reads a variable only where it is a command's
// program, and a text that can't be read is held by no rule, so it never answers UnreadText.
func ValuedAsRead(patterns []string, line string) (rule, name string) {
	return valued(patterns, line, true)
}

func valued(patterns []string, line string, open bool) (rule, name string) {
	if len(patterns) == 0 || !strings.ContainsAny(line, "$`") {
		return "", ""
	}
	said, err := Said(line)
	if err != nil {
		return "", ""
	}
	v := &values{
		patterns: patterns, line: line, of: map[string][]string{}, whole: map[string]string{},
		unsaid: map[string]bool{}, pushes: !open && slices.ContainsFunc(patterns, gatesPush), open: open, seen: map[string]bool{line: true},
	}
	v.collect(line, 0)
	for _, a := range said.Assignments {
		name, known := a.Name.Value()
		if _, read := a.Value.Value(); known && !read && a.Value.Written == "" {
			v.unsaid[name] = true
		}
	}
	if rule, name = v.runs(line, 0); rule != "" || open {
		return rule, name
	}
	return v.sums()
}

// values are what a line's variables may hold, of, each in the order the line
// sets it.
type values struct {
	patterns []string
	line     string
	of       map[string][]string
	whole    map[string]string // what each was last set to, an array's elements joined
	unsaid   map[string]bool   // the names read, printf -v and their like fill
	pushes   bool              // whether patterns gate a push, and text that can't be read may be one
	open     bool              // whether text that can't be read is let through
	ints     []string          // the names declared -i, whose every value is a sum
	sum      []string          // the texts Bash reads as a sum
	seen     map[string]bool   // the scripts read
}

var (
	assigns = regexp.MustCompile(`(^|[\s;&|(){}'"])[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?\+?=`)
	ident   = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	intFlag = regexp.MustCompile(`^-[A-Za-z]*i`)
	// rereads is a line that names what reads a word it is given as a script: a shell, eval, trap or env -S.
	rereads = regexp.MustCompile(`(?i)(^|[^\w.-])(eval|trap|env|` + strings.Join(Shells(), "|") + `)(\.exe)?($|[^\w.-])`)
	// ref is a variable's expansion, its name the first group or the second.
	ref = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)[^{}]*\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
)

// sumTests are the tests of [[ ]] that read both sides as sums.
var sumTests = []syntax.BinTestOperator{syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr} //nolint:gochecknoglobals // read only

// collect adds what script sets and where it does sums, and those of each
// word of it that sets a variable, which a shell or eval may be given.
func (v *values) collect(script string, depth int) {
	if depth > MaxDepth {
		return
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		return
	}
	src := func(from, to syntax.Pos) string { return cut(script, from, to) }
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Assign:
			v.assign(x, src)
		case *syntax.DeclClause:
			v.declare(x, src)
		case *syntax.WordIter:
			for _, w := range x.Items {
				v.set(x.Name.Value, unquoted(src(w.Pos(), w.End())), false)
			}
		case *syntax.Redirect:
			if x.Hdoc != nil {
				v.inside(src(x.Hdoc.Pos(), x.Hdoc.End()), depth)
			}
		case *syntax.Word:
			if s := src(x.Pos(), x.End()); assigns.MatchString(s) {
				v.inside(unquoted(s), depth)
			}
		case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.LetClause, *syntax.CStyleLoop:
			v.sum = append(v.sum, src(n.Pos(), n.End()))
		case *syntax.BinaryTest:
			if slices.Contains(sumTests, x.Op) {
				v.sum = append(v.sum, src(x.Pos(), x.End()))
			}
		case *syntax.ParamExp:
			v.param(x, src)
		}
		return true
	})
}

// inside collects from text, a word or a here-document of a script, where it
// sets a variable.
func (v *values) inside(text string, depth int) {
	if assigns.MatchString(text) {
		v.collect(text, depth+1)
	}
}

func (v *values) assign(a *syntax.Assign, src func(from, to syntax.Pos) string) {
	if a.Name == nil || a.Naked {
		return
	}
	if a.Index != nil {
		v.sum = append(v.sum, src(a.Index.Pos(), a.Index.End()))
	}
	switch {
	case a.Value != nil && a.Index != nil:
		v.element(a.Name.Value, unquoted(src(a.Value.Pos(), a.Value.End())))
	case a.Value != nil:
		v.set(a.Name.Value, unquoted(src(a.Value.Pos(), a.Value.End())), a.Append)
	case a.Array != nil:
		if !a.Append {
			delete(v.whole, a.Name.Value)
			if len(a.Array.Elems) == 0 {
				v.set(a.Name.Value, "", false)
				delete(v.whole, a.Name.Value)
			}
		}
		for _, e := range a.Array.Elems {
			if e.Value != nil {
				v.element(a.Name.Value, unquoted(src(e.Value.Pos(), e.Value.End())))
			}
		}
	}
}

// declare takes the names a declare with -i sets as sums.
func (v *values) declare(d *syntax.DeclClause, src func(from, to syntax.Pos) string) {
	if !slices.ContainsFunc(d.Args, func(a *syntax.Assign) bool {
		return a.Naked && a.Value != nil && intFlag.MatchString(src(a.Value.Pos(), a.Value.End()))
	}) {
		return
	}
	for _, a := range d.Args {
		if a.Name != nil {
			v.ints = append(v.ints, a.Name.Value)
		}
	}
}

// param takes the sums of one expansion: its index, its slice, and ${x@P},
// which runs the substitutions in x.
func (v *values) param(p *syntax.ParamExp, src func(from, to syntax.Pos) string) {
	at := []syntax.ArithmExpr{p.Index}
	if p.Slice != nil {
		at = append(at, p.Slice.Offset, p.Slice.Length)
	}
	for _, e := range at {
		if e != nil {
			v.sum = append(v.sum, src(e.Pos(), e.End()))
		}
	}
	if p.Param != nil && p.Exp != nil && p.Exp.Op == syntax.OtherParamOps {
		v.sum = append(v.sum, p.Param.Value)
	}
}

// set adds text to what name may hold, after what it was set to last where add
// is, which is name's own expansion where the line did not say.
func (v *values) set(name, text string, add bool) {
	if add {
		before, said := v.whole[name]
		if !said {
			before = "${" + name + "}"
		}
		text = before + text
	}
	v.whole[name] = text
	v.may(name, text)
}

// element adds text, an element of the array name, to what name may hold: alone,
// and after the elements before it.
func (v *values) element(name, text string) {
	v.may(name, text)
	if before, said := v.whole[name]; said {
		text = before + " " + text
	}
	v.whole[name] = text
	v.may(name, text)
}

func (v *values) may(name, text string) {
	if !slices.Contains(v.of[name], text) {
		v.of[name] = append(v.of[name], text)
	}
}

// runs is the first rule a command of script runs once the variables in its
// words are what the line sets them to, and the first variable of that command.
func (v *values) runs(script string, depth int) (rule, name string) {
	said, err := Said(script)
	if err != nil {
		return "", "" // the caller's Gated held it by its words
	}
	for _, c := range said.Commands {
		w := Words(c.Words)
		if len(w) == 0 || v.open && !ref.MatchString(w[0]) {
			continue
		}
		if name := v.unread(w, said.Options); name != "" {
			return UnreadText, name
		}
		name, n := v.held(w) // a skein job's command is given quoted, so c.Literal says nothing
		for k := range n {
			filled := v.fill(w, k)
			if v.pushes && Program(w[0]) == gitCmd && hiddenSubcommand(filled) != "" {
				return UnreadText, name
			}
			if rule := v.command(filled, ref.MatchString(w[0]), depth); rule != "" {
				return rule, name
			}
		}
	}
	return "", ""
}

// unread is the variable whose text words, a command of a script with options,
// run where the line does not say that text and it may be a push, "" for none.
func (v *values) unread(words []string, options []bash.Option) string {
	if !v.pushes {
		return ""
	}
	if name := alone(words[0]); name != "" {
		switch {
		case v.unsaid[name] && listsPush(v.line), len(v.of[name]) == 0 && len(words) == 1 && givenAsScript(words[0], options):
			return name
		}
	}
	if Program(words[0]) != gitCmd {
		return ""
	}
	if m := ref.FindStringSubmatch(hiddenSubcommand(words)); m != nil {
		if name := m[1] + m[2]; v.unsaid[name] || len(v.of[name]) == 0 {
			return name
		}
	}
	return ""
}

// alone is the variable word is the expansion of and nothing more, "" for none.
func alone(word string) string {
	if m := ref.FindStringSubmatch(word); m != nil && m[0] == word {
		return m[1] + m[2]
	}
	return ""
}

// givenAsScript is whether word is what a shell is given as its script: go-shell
// gives it as a command in the shell's place, and beside it among options, since
// it may be one.
func givenAsScript(word string, options []bash.Option) bool {
	return slices.ContainsFunc(options, func(o bash.Option) bool {
		_, known := o.Name.Value()
		return o.Start && !known && unquoted(o.Name.Written) == word
	})
}

// command is the rule words, one command with its variables filled in, is held
// by. Only a program that came of a variable, whose text is read again as
// eval's is, and a shell, which reads a script, are read as a script; any other
// is matched as it stands. Text that can't be read is held only where the line
// has something that reads it as a script: Bash itself only splits it into words.
func (v *values) command(words []string, again bool, depth int) string {
	if len(words) == 0 {
		return ""
	}
	if sh, _ := Shell(words); !again && sh == "" {
		return v.matched(words)
	}
	out := make([]string, len(words))
	for i, w := range words {
		if out[i] = quoted(w); i == 0 && again {
			out[i] = w
		}
	}
	rule, broken := v.reads(strings.Join(out, " "), depth)
	if broken && !rereads.MatchString(v.line) {
		return v.matched(strings.Fields(strings.Join(words, " ")))
	}
	return rule
}

// matched is the first rule that holds words as they stand.
func (v *values) matched(words []string) string {
	c := ReadCommand(Words(words))
	if i := slices.IndexFunc(v.patterns, c.Match); i >= 0 {
		return v.patterns[i]
	}
	return ""
}

// reads is the rule script is held by, itself or by what its variables hold,
// and whether that is for no shell reading it.
// A script is read once, and past a bound the line is held as an unread one
// is, by its words.
func (v *values) reads(script string, depth int) (rule string, broken bool) {
	if v.seen[script] {
		return "", false
	}
	v.seen[script] = true
	if depth >= MaxDepth || len(v.seen) > maxScripts {
		if v.open {
			return "", false
		}
		return v.worded(), false
	}
	rule, _, err := Gated(v.patterns, script)
	switch {
	case err != nil && v.open:
		return "", true
	case rule != "":
		return rule, false
	case err != nil:
		return UnreadText, true
	case v.pushes && Hidden(v.patterns, script) != "":
		return UnreadText, false
	}
	rule, _ = v.runs(script, depth+1)
	return rule, false
}

// worded is the first rule whose literal words stand in the line.
func (v *values) worded() string {
	for _, p := range v.patterns {
		if lit := literal(p); lit != "" && strings.Contains(v.line, lit) {
			return p
		}
	}
	return ""
}

// held is the first variable of words the line sets, and how many values the
// one with the most may hold.
func (v *values) held(words []string) (name string, most int) {
	for _, w := range words {
		for _, m := range ref.FindAllStringSubmatch(w, -1) {
			if n := len(v.of[m[1]+m[2]]); n > 0 {
				if name == "" {
					name = m[1] + m[2]
				}
				most = max(most, n)
			}
		}
	}
	return name, most
}

// fill is words with each variable its value k, or its last. The word after
// the program is split where it is a variable alone, as a subcommand in one is;
// any other stays one word.
func (v *values) fill(words []string, k int) []string {
	out := make([]string, 0, len(words))
	for i, w := range words {
		text := ref.ReplaceAllStringFunc(w, func(r string) string {
			m := ref.FindStringSubmatch(r)
			held := v.of[m[1]+m[2]]
			if len(held) == 0 {
				return r
			}
			return held[min(k, len(held)-1)]
		})
		if i == 1 && ref.FindString(w) == w && !strings.ContainsAny(text, "$`") {
			out = append(out, strings.Fields(text)...)
			continue
		}
		out = append(out, text)
	}
	return out
}

// sums is the first rule a substitution runs in what a variable named in a sum
// holds, and that variable: Bash reads the value as a sum in its turn.
func (v *values) sums() (rule, name string) {
	for _, n := range v.ints {
		v.sum = append(v.sum, v.of[n]...)
	}
	seen := map[string]bool{}
	for i := 0; i < len(v.sum); i++ { // v.sum grows by what each name holds
		for _, name := range ident.FindAllString(v.sum[i], -1) {
			if seen[name] {
				continue
			}
			seen[name] = true
			for _, text := range v.of[name] {
				v.sum = append(v.sum, text)
				// a here-document's body: its substitutions run, its words don't
				if rule, _ := v.reads(": <<SKEIN_SUM\n"+text+"\nSKEIN_SUM\n", 0); rule != "" {
					return rule, name
				}
			}
		}
	}
	return "", ""
}

// cut is script from one place to another.
func cut(script string, from, to syntax.Pos) string {
	a, b := int(from.Offset()), int(to.Offset())
	if a > b || b > len(script) {
		return ""
	}
	return script[a:b]
}

// unquoted is a word's text as a program is given it, its quotes taken off and
// what the shell expands left as written; the word itself where it can't be read.
func unquoted(word string) string {
	cmds, err := bash.Commands(": "+word, bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	if err != nil {
		return word
	}
	for _, c := range cmds {
		if len(c.Words) == 2 && c.Words[0] == ":" {
			return c.Words[1]
		}
	}
	return ""
}

// quoted is word as one word of a script. shell.Quote is for a line a person pastes and refuses a
// word with a line end or a rune that does not show, which a script carries.
func quoted(word string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(word, "\x00", ""), "'", `'\''`) + "'"
}
