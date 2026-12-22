// Package ask is a person at a terminal for a test: the answers to a
// go-console session's questions, asked as plain lines. It imports
// nothing of the module, so a test that answers questions is not re-run on
// every change that reaches the binary, as one that imports clitest is.
package ask

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// Person is somebody at a terminal answering a session's questions as plain
// lines: a session's input and its output both, on a Terminal that is
// interactive and accessible, so every question is asked as lines a test can
// read and answered with one. It stands in for the old ui package's
// AnswerWith and ReplyWith, which go-console has no counterpart of.
//
// Each time the session reads, Person reads the question just asked off what
// the session wrote since the last answer, records it in Asked and answers it:
// a yes or no from Yes, given the question as the program put it (lower case
// first, no question mark), and a typed answer or a pick from Reply, given its
// title. A pick's reply is a word of the row to take as it is shown, its
// label or its blurb (a row's Value is never shown); a pick can't be backed
// out of by lines (huh takes its first row), so a false reply to one is an
// error that ends the session's input.
type Person struct {
	Yes   func(what string) bool
	Reply func(title string) (string, bool)

	mu    sync.Mutex
	out   strings.Builder
	mark  int
	asked []string
	typed string // the last typed question answered

	replied string // typed's answer
}

// Write is what the session prints, to both its streams.
func (p *Person) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Write(b)
}

// Read answers the question the session has just asked, one line a read.
func (p *Person) Read(b []byte) (int, error) {
	p.mu.Lock()
	said := p.out.String()[p.mark:]
	p.mark = p.out.Len()
	p.mu.Unlock()
	line, err := p.answer(said)
	if err != nil {
		return 0, err
	}
	return copy(b, line+"\n"), nil
}

// Asked is every question asked, in order: a yes or no as the program put it,
// a typed question or a pick by its title.
func (p *Person) Asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// Said is everything the session printed.
func (p *Person) Said() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *Person) ask(q string) {
	p.mu.Lock()
	p.asked = append(p.asked, q)
	p.typed = "" // another question: the last typed one may come again
	p.mu.Unlock()
}

func (p *Person) answer(said string) (string, error) {
	lines := strings.Split(said, "\n")
	last := lines[len(lines)-1]
	switch {
	case strings.HasSuffix(last, "[y/N] ") || strings.HasSuffix(last, "[Y/n] "):
		what := strings.TrimSuffix(strings.TrimSpace(last[:len(last)-len("[y/N] ")]), "?")
		what = lowerFirst(what)
		p.ask(what)
		if p.Yes != nil && p.Yes(what) {
			return "y", nil
		}
		return "n", nil
	case strings.HasPrefix(last, "Enter a number between") || strings.HasPrefix(last, "There is only one option"):
		return p.pick(lines)
	}
	title := strings.TrimSpace(last)
	got := ""
	if p.Reply != nil {
		if r, ok := p.Reply(title); ok {
			got = r
		}
	}
	// a typed question asked again refused the reply, and would refuse the same
	// one for ever, each round printed and kept here until the machine's memory
	// is gone: end the input, which ends the question. Another reply is a person
	// who read why
	p.mu.Lock()
	again := title == p.typed && got == p.replied
	p.mu.Unlock()
	if again {
		return "", fmt.Errorf("the question %q was asked again: its reply was refused", title)
	}
	p.ask(title)
	p.mu.Lock()
	p.typed, p.replied = title, got // after ask, which forgets the one before
	p.mu.Unlock()
	return got, nil
}

// pick finds the title above the first row, and the row whose words hold the
// reply, and answers with its number.
func (p *Person) pick(lines []string) (string, error) {
	first := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "1. ") {
			first = i
			break
		}
	}
	if first < 1 {
		return "", fmt.Errorf("a pick with no rows in %q", strings.Join(lines, "\n"))
	}
	title := strings.TrimSpace(lines[first-1])
	p.ask(title)
	got, ok := "", false
	if p.Reply != nil {
		got, ok = p.Reply(title)
	}
	if !ok {
		return "", fmt.Errorf("%q: a pick can't be backed out of by lines", title)
	}
	// a row's label first, its first word, and only then a word of its blurb
	for _, label := range []bool{true, false} {
		for i := first; i < len(lines); i++ {
			n, row, cut := strings.Cut(lines[i], ". ")
			if _, err := strconv.Atoi(n); !cut || err != nil {
				continue // a gap between groups, or the prompt under the rows
			}
			words := strings.Fields(row)
			if label && len(words) > 0 {
				words = words[:1]
			}
			if slices.Contains(words, got) {
				return n, nil
			}
		}
	}
	return "", fmt.Errorf("%q: no row holds %q", title, got)
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

var _ io.ReadWriter = (*Person)(nil)
