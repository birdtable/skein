package gate

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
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
// program or an earlier call is not in the line and is not read.
func Valued(patterns []string, line string) (rule, name string) {
	if len(patterns) == 0 || !strings.Contains(line, "=") && !loop.MatchString(line) {
		return "", ""
	}
	if _, err := Read(line); err != nil {
		return "", ""
	}
	v := &values{patterns: patterns, line: line, of: map[string][]string{}, seen: map[string]bool{line: true}}
	v.collect(line, 0)
	if len(v.of) == 0 {
		return "", ""
	}
	if rule, name = v.runs(line, 0); rule != "" {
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
	ints     []string        // the names declared -i, whose every value is a sum
	sum      []string        // the texts Bash reads as a sum
	seen     map[string]bool // the scripts read
}

var (
	loop    = regexp.MustCompile(`\b(for|select)\s`)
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
	case a.Value != nil:
		v.set(a.Name.Value, unquoted(src(a.Value.Pos(), a.Value.End())), a.Append)
	case a.Array != nil:
		all := make([]string, 0, len(a.Array.Elems))
		for _, e := range a.Array.Elems {
			if e.Value == nil {
				continue
			}
			s := unquoted(src(e.Value.Pos(), e.Value.End()))
			all = append(all, s)
			v.set(a.Name.Value, s, false)
		}
		v.set(a.Name.Value, strings.Join(all, " "), false)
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

// set adds text to what name may hold, after what it held last where add is.
func (v *values) set(name, text string, add bool) {
	held := v.of[name]
	if add && len(held) > 0 {
		text = held[len(held)-1] + text
	}
	if !slices.Contains(held, text) {
		v.of[name] = append(held, text)
	}
}

// runs is the first rule a command of script runs once the variables in its
// words are what the line sets them to, and the first variable of that command.
func (v *values) runs(script string, depth int) (rule, name string) {
	cmds, err := Read(script)
	if err != nil {
		return "", "" // the caller's Gated held it by its words
	}
	for _, c := range cmds {
		w := Words(c.Words)
		name, n := v.held(w) // a skein job's command is given quoted, so c.Literal says nothing
		for k := range n {
			if rule := v.command(v.fill(w, k), ref.MatchString(w[0]), depth); rule != "" {
				return rule, name
			}
		}
	}
	return "", ""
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
	rule := v.reads(strings.Join(out, " "), depth)
	if rule == UnreadText && !rereads.MatchString(v.line) {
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

// reads is the rule script is held by, itself or by what its variables hold.
// A script is read once, and past a bound the line is held as an unread one
// is, by its words.
func (v *values) reads(script string, depth int) string {
	if v.seen[script] {
		return ""
	}
	v.seen[script] = true
	if depth >= MaxDepth || len(v.seen) > maxScripts {
		return v.worded()
	}
	rule, _, err := Gated(v.patterns, script)
	switch {
	case rule != "":
		return rule
	case err != nil:
		return UnreadText
	}
	rule, _ = v.runs(script, depth+1)
	return rule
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
		if i == 1 && ref.FindString(w) == w {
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
				if rule := v.reads(": <<SKEIN_SUM\n"+text+"\nSKEIN_SUM\n", 0); rule != "" {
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

// quoted is word as one word of a script.
func quoted(word string) string {
	s, err := shell.Quote(shell.POSIX, []string{word})
	if err != nil {
		return "''" // a byte no shell passes on: no program is given it
	}
	return s
}
