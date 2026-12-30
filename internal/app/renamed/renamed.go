// Package renamed finds the names 0.6 retires in what a fleet's agents read:
// its config and its allow rules, its cards and its skills. An agent types
// what its card says, so a card with an old name is a refused command.
package renamed

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// A Finding is one line of a file that types a retired name.
type Finding struct {
	File string
	Line int
	// Names are the retired names on the line, each once, in order.
	Names []retired.Name
}

// Says is the finding's words after its file and line.
func (f Finding) Says() string {
	lines := make([]string, len(f.Names))
	for i, n := range f.Names {
		lines[i] = n.Line()
	}
	return strings.Join(lines, "; ")
}

// The endings of a card or a skill, and of a config file.
const (
	markdown = ".md"
	tomlFile = ".toml"
)

// In is each line of src, the file at path, that types a retired name, in
// order. In a Markdown file and in a TOML string of several lines a command is
// what stands in code, since "skein status" in a sentence is no command.
// Elsewhere it is any text but a comment.
func In(path string, src []byte) []Finding {
	var typed func(line string) []string
	switch strings.ToLower(filepath.Ext(path)) {
	case tomlFile:
		typed = tomlText()
	case markdown:
		typed = markdownCode()
	default:
		typed = func(l string) []string { return []string{l} }
	}
	var out []Finding
	n := 0
	for l := range strings.Lines(string(src)) {
		n++
		var on []retired.Name
		for _, text := range typed(strings.TrimRight(l, "\r\n")) {
			for _, name := range all(text) {
				if !slices.Contains(on, name) {
					on = append(on, name)
				}
			}
		}
		if len(on) > 0 {
			out = append(out, Finding{File: path, Line: n, Names: on})
		}
	}
	return out
}

var (
	// call is skein and the words after it, up to what ends a command in a
	// shell, a rule or a quote.
	call = regexp.MustCompile("(?:^|[^\\w./-])skein((?:[ \\t]+[^\\s`\"'()|;&,]+)+)")
	// more is the rest of a call past an argument in quotes, whose own words
	// are no part of the command.
	more   = regexp.MustCompile("^(?:[ \\t]+(?:\\\\?\"[^\"]*\"|'[^']*'|[^\\s`\"'()|;&,]+))+")
	quoted = regexp.MustCompile(`'[^']*'|\\?"[^"]*"`)
	env    = regexp.MustCompile(`\bSKEIN_[A-Z_]+\b`)
	span   = regexp.MustCompile("`+([^`]+)`+")
)

// all is every retired name text types.
func all(text string) []retired.Name {
	var out []retired.Name
	for _, m := range call.FindAllStringSubmatchIndex(text, -1) {
		plain := strings.TrimRight(text[m[2]:m[3]], " \t\\") // a quote in a TOML string has its backslash before it
		words := strings.Fields(plain + quoted.ReplaceAllString(more.FindString(text[m[2]+len(plain):]), "x"))
		for i, w := range words {
			words[i] = strings.TrimRight(w, ".:*\\") // a rule's send:*, a sentence's end
		}
		words = slices.DeleteFunc(words, func(w string) bool { return w == "" })
		if i := slices.Index(words, "--"); i >= 0 {
			words = words[:i] // what follows is a job's own command
		}
		if n, ok := inLine(words); ok {
			out = append(out, n)
		}
		if n, ok := retired.Find(retired.Flag, retired.Apply); ok && has(words, retired.Apply) {
			out = append(out, n)
		}
	}
	for _, v := range env.FindAllString(text, -1) {
		if n, ok := retired.Find(retired.Env, v); ok {
			out = append(out, n)
		}
	}
	return out
}

// inLine is the retired name the words after skein hold. A command of today's
// keeps its own flags, a noun's list (skein team list) among them; only one
// that names a noun alone, or none, can be an old form.
func inLine(words []string) (retired.Name, bool) {
	lists := len(words) > 1 && words[1] == names.List && slices.Contains([]string{names.Fleet, names.Team, names.Agent, names.Kind}, words[0])
	if !lists && !strings.Contains(names.Typed(words), " ") {
		if n, ok := retired.TypedFlag(words); ok {
			return n, true
		}
		if n, ok := retired.Typed(words); ok {
			return n, true
		}
	}
	if has(words, "--project") {
		return retired.Find(retired.Flag, "--project")
	}
	return retired.Name{}, false
}

// has is whether words hold flag, alone or with its value after "=".
func has(words []string, flag string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return w == flag || strings.HasPrefix(w, flag+"=") })
}

// markdownCode gives a Markdown file's code, line by line: a fence's lines,
// an indented block's and each span.
func markdownCode() func(string) []string {
	fence := ""
	return func(l string) []string {
		t := strings.TrimSpace(l)
		if mark := t[:min(len(t), 3)]; mark == "```" || mark == "~~~" {
			switch fence {
			case "":
				fence = mark
			case mark:
				fence = ""
			}
			return nil
		}
		if fence != "" || strings.HasPrefix(l, "    ") && strings.HasPrefix(t, "skein ") {
			return []string{l}
		}
		var out []string
		for _, m := range span.FindAllStringSubmatch(l, -1) {
			out = append(out, m[1])
		}
		return out
	}
}

// tomlText gives a TOML file's text without its comments, line by line, and a
// string of several lines as the Markdown it is.
func tomlText() func(string) []string {
	long, code := "", markdownCode()
	return func(l string) []string {
		if long != "" {
			text, _, ends := strings.Cut(l, long)
			if ends {
				long = ""
			}
			return code(text)
		}
		for i, quote := 0, byte(0); i < len(l); i++ {
			switch c := l[i]; {
			case quote == 0 && c == '#':
				return []string{l[:i]}
			case quote == 0 && (strings.HasPrefix(l[i:], `"""`) || strings.HasPrefix(l[i:], "'''")):
				if mark := l[i : i+3]; !strings.Contains(l[i+3:], mark) {
					long, code = mark, markdownCode()
				}
				return []string{l}
			case quote == 0 && (c == '"' || c == '\''):
				quote = c
			case quote == '"' && c == '\\':
				i++
			case c == quote:
				quote = 0
			}
		}
		return []string{l}
	}
}

// Files is what the agents of the roster at path read beside it, by path: the
// roster, skein.md, CLAUDE.md and AGENTS.md, the Markdown and TOML under kinds
// and agents, and the skills and settings under .claude. No other Markdown
// there is read: a project's changelog says old names and is right to. A file
// that isn't there is left out, and a folder that can't be read is an error.
func Files(path string) ([]string, error) {
	dir := filepath.Dir(path)
	out := there(path, filepath.Join(dir, "skein.md"), filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "AGENTS.md"))
	for _, in := range []struct {
		folder string
		exts   []string
	}{
		{"kinds", []string{markdown, tomlFile}},
		{"agents", []string{markdown, tomlFile}},
		{filepath.Join(".claude", "skills"), []string{markdown}},
		{filepath.Join(".claude", "commands"), []string{markdown}},
	} {
		root := filepath.Join(dir, in.folder)
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			switch {
			case err != nil && p == root && errors.Is(err, fs.ErrNotExist):
				return nil
			case err != nil:
				return err
			case e.Type().IsRegular() && slices.Contains(in.exts, strings.ToLower(filepath.Ext(p))):
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return append(out, there(filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json"))...), nil
}

// there is the files of paths that are there. One that can't be asked after is
// kept, so reading it says why.
func there(paths ...string) []string {
	return slices.DeleteFunc(paths, func(p string) bool {
		_, err := os.Stat(p)
		return errors.Is(err, fs.ErrNotExist)
	})
}

// Read is every finding in files, each file read once, in their order.
func Read(files []string) ([]Finding, error) {
	var out []Finding
	for _, p := range files {
		b, err := os.ReadFile(p) //nolint:gosec // the roster's own files
		if err != nil {
			return nil, err
		}
		out = append(out, In(p, b)...)
	}
	return out, nil
}
