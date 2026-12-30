package gate

// The scripts a line writes to a shell's standard input through
// a pipe, from <(…), or to the shell a skein job runs.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// inputProbe is the script readsScript gives a shell: a word no line writes.
const inputProbe = "skein-reads-this-as-a-script"

// echoOption is one of echo's option words.
var echoOption = regexp.MustCompile(`^-[neE]+$`)

// fed are the shells of line that read a script the line writes, each as a line of its own that
// gives the shell its script in a here-string. What a program or a file writes is not in the line,
// so a shell that reads that is left out.
func fed(line string) []string {
	if !strings.ContainsAny(line, "|<") {
		return nil
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(line), "")
	if err != nil {
		return nil // the caller has read the line, or refused it
	}
	t := feeds{line: line}
	syntax.Walk(f, func(n syntax.Node) bool {
		if s, ok := n.(*syntax.Stmt); ok {
			t.stmt(s)
		}
		return true
	})
	return t.out
}

// feeds is a line, and what fed gives of it so far.
type feeds struct {
	line string
	out  []string
}

func (t *feeds) src(n syntax.Node) string { return cut(t.line, n.Pos(), n.End()) }

// stmt takes the scripts s gives: to the readers behind its pipe, by its own redirect, and in the
// script a shell is given by -c.
func (t *feeds) stmt(s *syntax.Stmt) {
	if b, ok := s.Cmd.(*syntax.BinaryCmd); ok && isPipe(b) {
		if text := t.writes(b.X); text != "" {
			for _, r := range readers(b.Y) {
				t.give(r, text)
			}
		}
	}
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok {
		return
	}
	if in := input(s); in != nil {
		text := t.redirected(in)
		if in.Op == syntax.RdrIn || len(t.carried(call)) > 0 {
			t.give(s, text)
		} else if readsScript(t.src(call)) {
			t.out = append(t.out, fed(text)...) // go-shell reads the script itself
		}
	}
	words := t.words(call)
	if len(jobArgv(words)) > 0 {
		return // read again as a line of its own
	}
	if at := slices.IndexFunc(words, scriptFlag.MatchString); at > 0 && at+1 < len(words) &&
		slices.ContainsFunc(words[:at], func(w string) bool { return slices.Contains(Shells(), Program(w)) }) {
		t.out = append(t.out, fed(words[at+1])...)
	}
}

// give adds reader with text on its input, where it is a shell that reads it as its script.
func (t *feeds) give(reader *syntax.Stmt, text string) {
	line := t.src(reader.Cmd)
	if argv := t.carried(reader.Cmd); len(argv) > 0 {
		words := make([]string, len(argv))
		for i, w := range argv {
			words[i] = quoted(w)
		}
		line = strings.Join(words, " ")
	}
	if strings.TrimSpace(text) != "" && readsScript(line) {
		t.out = append(t.out, line+" <<<"+quoted(text))
	}
}

// carried is the command cmd's skein job runs, through any job in it, nil for any other command.
func (t *feeds) carried(cmd syntax.Command) (argv []string) {
	call, ok := cmd.(*syntax.CallExpr)
	if !ok {
		return nil
	}
	cmds, err := bash.Commands(t.src(call), bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	if err != nil {
		return nil
	}
	for _, c := range cmds {
		for next := jobArgv(c.Words); len(next) > 0; next = jobArgv(next) {
			argv = next
		}
	}
	return argv
}

// writes is what s writes to its output as far as the line says it: what echo and printf are given,
// and the here-document of a cat.
func (t *feeds) writes(s *syntax.Stmt) string {
	switch c := s.Cmd.(type) {
	case *syntax.CallExpr:
		return t.wrote(s, t.words(c))
	case *syntax.Block:
		return t.all(c.Stmts)
	case *syntax.Subshell:
		return t.all(c.Stmts)
	case *syntax.BinaryCmd:
		if !isPipe(c) {
			return t.all([]*syntax.Stmt{c.X, c.Y})
		}
		if call, ok := c.Y.Cmd.(*syntax.CallExpr); ok && input(c.Y) == nil {
			if w := t.words(call); len(w) > 0 && (Program(w[0]) == "tee" || Program(w[0]) == "cat" && len(w) == 1) {
				return t.writes(c.X)
			}
		}
		return t.writes(c.Y)
	}
	return ""
}

func (t *feeds) all(stmts []*syntax.Stmt) string {
	var out strings.Builder
	for _, s := range stmts {
		out.WriteString(t.writes(s) + "\n")
	}
	return strings.TrimSpace(out.String())
}

// wrote is writes of words, the simple command of s.
func (t *feeds) wrote(s *syntax.Stmt, words []string) string {
	if len(words) == 0 {
		return ""
	}
	switch args := words[1:]; Program(words[0]) {
	case "echo":
		escapes := false
		for len(args) > 0 && echoOption.MatchString(args[0]) {
			escapes = escapes || strings.Contains(args[0], "e")
			args = args[1:]
		}
		text := strings.Join(args, " ")
		if escapes {
			return formatted(strings.ReplaceAll(text, "%", "%%"), nil)
		}
		return strings.ReplaceAll(text, `\n`, "\n") // zsh's echo and most sh's end a line there
	case "printf":
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		if len(args) > 0 && args[0] != "-v" {
			return formatted(args[0], args[1:])
		}
	case "cat":
		if in := input(s); in != nil {
			return t.redirected(in)
		}
	}
	return ""
}

// formatted is what printf writes of format and args, and the words themselves, a line each, where
// the format can't be read.
func formatted(format string, args []string) string {
	var out strings.Builder
	for {
		text, used, err := expand.Format(nil, format, args)
		if err != nil {
			return strings.Join(append([]string{format}, args...), "\n")
		}
		out.WriteString(text)
		if args = args[min(used, len(args)):]; used == 0 || len(args) == 0 {
			return out.String()
		}
	}
}

// redirected is the text in gives, "" where the line does not hold it.
func (t *feeds) redirected(in *syntax.Redirect) string {
	switch {
	case in.Hdoc != nil:
		return t.src(in.Hdoc)
	case in.Op == syntax.WordHdoc:
		return unquoted(t.src(in.Word))
	case in.Op == syntax.RdrIn && len(in.Word.Parts) == 1:
		if p, ok := in.Word.Parts[0].(*syntax.ProcSubst); ok {
			return t.all(p.Stmts)
		}
	}
	return ""
}

// words are call's, their quotes taken off.
func (t *feeds) words(call *syntax.CallExpr) []string {
	out := make([]string, 0, len(call.Args))
	for _, w := range call.Args {
		out = append(out, unquoted(t.src(w)))
	}
	return out
}

func isPipe(b *syntax.BinaryCmd) bool { return b.Op == syntax.Pipe || b.Op == syntax.PipeAll }

// input is the redirect that gives s its standard input, the last of them, nil for none.
func input(s *syntax.Stmt) (in *syntax.Redirect) {
	for _, r := range s.Redirs {
		switch r.Op {
		case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			if r.N == nil || r.N.Value == "0" {
				in = r
			}
		default: // a redirect of its output
		}
	}
	return in
}

// readers are the simple commands of s that read the input s is given.
func readers(s *syntax.Stmt) (out []*syntax.Stmt) {
	syntax.Walk(s, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Stmt:
			if input(x) != nil {
				return false
			}
			if _, ok := x.Cmd.(*syntax.CallExpr); ok {
				out = append(out, x)
				return false
			}
			if b, ok := x.Cmd.(*syntax.BinaryCmd); ok && isPipe(b) {
				out = append(out, readers(b.X)...)
				return false
			}
		case *syntax.FuncDecl:
			return false
		}
		return true
	})
	return out
}

// readsScript is whether command, a simple command, is a shell that reads its standard input as its
// script, or may: go-shell gives a here-string's commands in such a shell's place.
func readsScript(command string) bool {
	cmds, err := bash.Commands(command+" <<<"+inputProbe, bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	return err == nil && slices.ContainsFunc(cmds, func(c bash.Command) bool {
		return len(c.Words) == 1 && c.Words[0] == inputProbe
	})
}
