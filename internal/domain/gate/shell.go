// Package gate is the push and deploy gate's matcher: which simple commands a Bash line runs, read as a shell
// reads them, and whether one of them is a gated command. A word inside
// quotes, a comment, or a heredoc's body is never a command, which is what
// a guard that grepped the whole text got wrong. The line is read by go-shell's shell/bash, over
// mvdan.cc/sh, which walks every compound command and function body too:
// the hand parser it replaces read `{ git push; }` as a
// command named "{".
package gate

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// gitCmd is the git program's name.
const gitCmd = "git"

// pushCmd is the subcommand of git that sends commits.
const pushCmd = "push"

// MaxDepth bounds how deep sh -c, eval and trap scripts nest before a line
// is read as unparsed.
const MaxDepth = 8

// MaxCommand is the longest line the matcher reads; longer is unparsed.
const MaxCommand = 256 << 10

// ErrUnparsed is a line the matcher could not read as a shell would: a
// syntax error, a nesting too deep, a line too long, or a wrapper option it
// does not know. The gate holds it.
var ErrUnparsed = bash.ErrUnparsed

// Commands are the simple commands line runs, each as its words, with
// leading variable assignments and wrappers (env, command, nohup, time,
// nice, timeout, sudo, doas, exec) taken off, git's global options taken
// out, and the commands of every compound command, function body,
// substitution, sh -c, eval and trap script added (bash.Commands).
func Commands(line string) ([][]string, error) {
	cmds, err := bash.Commands(line, bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	if err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, Words(c.Words))
	}
	return out, nil
}

// exeEnd is a Windows program's .exe in a line no shell reads, with the quote
// that closes its path.
var exeEnd = regexp.MustCompile(`(?i)\.exe\b['"]?`)

// Named is words with a Windows program's .exe, in any case, taken off its
// program, with the dots and spaces after it that Windows drops, so a rule
// for gh holds gh.exe. The path stays as the line wrote it, since a rule may
// name it; git alone, which the gate reads itself, is git however the line
// names it (Program).
func Named(words []string) []string {
	if len(words) == 0 {
		return words
	}
	w := words[0]
	bare := strings.TrimRight(w, ". ")
	if at := len(bare) - len(retired.ProgramEnd); at > 0 && strings.EqualFold(bare[at:], retired.ProgramEnd) {
		w = bare[:at]
	}
	if Program(w) == gitCmd {
		w = gitCmd
	}
	if w == words[0] {
		return words
	}
	return append([]string{w}, words[1:]...)
}

// Words are one command's words as a rule is matched against them: a Windows
// program without its .exe (Named), and git by its name alone, its options
// before the subcommand taken out.
func Words(w []string) []string {
	w = Named(w)
	if len(w) > 0 && path.Base(w[0]) == gitCmd {
		return gitGlobals(w)
	}
	return w
}

// gitGlobals takes git's options before its subcommand out: -C, -c, and
// every --opt and --opt=value.
func gitGlobals(w []string) []string {
	out := []string{gitCmd}
	i := 1
	for i < len(w) && strings.HasPrefix(w[i], "-") {
		switch w[i] {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env", "--super-prefix":
			i += 2
		default:
			i++
		}
	}
	if i < len(w) {
		out = append(out, w[i:]...)
	}
	return out
}

// Match is whether words, one simple command, match pattern, a rule's
// inside such as "git push *": word by word, a * word matches any words
// that follow, or none, and a word may hold * and ? as a glob. A pattern
// word that is a flag, as -n, matches only a word the command reads as an
// option, and reads it as the command does (flags.go). Both name their
// program as Named does, so a rule may be written with .exe or without, and
// a program is the rule's in any case, as Windows and a Mac's disk find it.
// A noun's own list, "skein agent --json", is read under its old names too,
// since no pattern holds it with every flag and none of the noun's verbs.
func Match(pattern string, words []string) bool { return ReadCommand(words).Match(pattern) }

// A Command is one simple command read for Match, once for however many
// patterns it is held against: an agent may have a thousand.
type Command struct{ named []argv }

// ReadCommand is words read for Match, under the old names Listed gives too.
func ReadCommand(words []string) Command {
	c := Command{named: []argv{readArgv(words)}}
	for _, old := range retired.Listed(words) {
		c.named = append(c.named, readArgv(old))
	}
	return c
}

// Match is whether the command matches pattern, as the function Match says.
func (c Command) Match(pattern string) bool {
	p := Named(strings.Fields(pattern))
	return slices.ContainsFunc(c.named, func(a argv) bool { return a.match(p, 0) })
}

// Gated is the first rule of rules, each a pattern, that a command of line
// runs, and the command. A line that can't be read is gated by the first
// rule whose literal words appear in it at all: the gate holds what it
// can't read, so it fails closed.
func Gated(patterns []string, line string) (rule string, command []string, err error) {
	cmds, err := Judged(line)
	if err != nil {
		bare := strings.ToLower(exeEnd.ReplaceAllString(line, ""))
		for _, p := range patterns {
			lit := literal(p)
			if lit != "" && (strings.Contains(line, lit) || strings.Contains(bare, strings.ToLower(exeEnd.ReplaceAllString(lit, "")))) {
				return p, nil, err
			}
		}
		return "", nil, err
	}
	for _, c := range cmds {
		cmd := ReadCommand(c)
		for _, p := range patterns {
			if cmd.Match(p) {
				return p, c, nil
			}
		}
	}
	return "", nil, nil
}

// literal is a pattern's words before its first glob.
func literal(p string) string {
	var out []string
	for _, w := range strings.Fields(p) {
		if strings.ContainsAny(w, "*?[") {
			break
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}
