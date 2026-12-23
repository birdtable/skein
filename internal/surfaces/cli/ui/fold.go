package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// foldNames is how many of a folded warning's subjects are named; the rest
// are counted.
const foldNames = 5

// subject is what a warning opens on: the agent, fleet, or file and line it is of.
var subject = regexp.MustCompile(`^[\w./\\-]+(:\d+)?`)

// A folded is one warning as first said, and the subject of each time it was.
type folded struct {
	line string
	of   []string
}

// shape is what line says of its subject, the same for each subject it is
// said of, and the subject.
func shape(line string) (says, of string) {
	of = subject.FindString(line)
	if of == "" {
		return line, ""
	}
	return strings.ReplaceAll(line, of, "\x00"), of
}

// add counts line in all, and is whether it is the first of its shape.
func add(all map[string]*folded, line string) (*folded, bool) {
	says, of := shape(line)
	f, seen := all[says]
	if !seen {
		f = &folded{line: line}
		all[says] = f
	}
	f.of = append(f.of, of)
	return f, !seen
}

// Fold is lines with those that say the same of another subject, or the same
// again, as one, in the first one's place: with how many times it was said and of whom.
func Fold(lines []string) []string {
	all, order := map[string]*folded{}, []*folded{}
	for _, l := range lines {
		if f, first := add(all, l); first {
			order = append(order, f)
		}
	}
	out := make([]string, 0, len(order))
	for _, f := range order {
		out = append(out, f.line+f.count())
	}
	return out
}

// count is how often f was said, and of whom where of more than one, "" for
// once.
func (f *folded) count() string {
	if len(f.of) == 1 {
		return ""
	}
	names := ""
	if of := distinct(f.of); len(of) > 1 {
		names = ": " + listed(of)
	}
	return fmt.Sprintf(" (%d times%s)", len(f.of), names)
}

// distinct is of with each subject once.
func distinct(of []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(slices.Clone(of), func(n string) bool {
		was := seen[n]
		seen[n] = true
		return was
	})
}

// listed is the first of names, and how many more there are.
func listed(names []string) string {
	if rest := len(names) - foldNames; rest > 0 {
		return strings.Join(names[:foldNames], ", ") + fmt.Sprintf(" and %d more", rest)
	}
	return strings.Join(names, ", ")
}

// Warns is Warn for each of lines, folded.
func Warns(lines []string) {
	for _, l := range Fold(lines) {
		Warn("%s", l)
	}
}

// folding is the warnings a run has said, while it folds them (FoldWarnings).
var folding struct { //nolint:gochecknoglobals // one run's, as Ended is
	sync.Mutex
	all   map[string]*folded
	order []*folded
}

// FoldWarnings has every Warn until end is called print a warning the first
// time it is said alone; end says how often each came again.
func FoldWarnings() (end func()) {
	folding.Lock()
	defer folding.Unlock()
	folding.all, folding.order = map[string]*folded{}, nil
	return func() {
		folding.Lock()
		order := folding.order
		folding.all, folding.order = nil, nil
		folding.Unlock()
		for _, f := range order {
			again := f.of[1:]
			if len(again) == 0 {
				continue
			}
			names := ""
			if of := slices.DeleteFunc(distinct(again), func(n string) bool { return n == f.of[0] }); len(of) > 0 {
				names = ": " + listed(of)
			}
			first, _, _ := strings.Cut(f.line, "\n")
			Warn("%d more like %q%s", len(again), first, names)
		}
	}
}

// repeated counts msg, and is whether the run has said it already.
func repeated(msg string) bool {
	folding.Lock()
	defer folding.Unlock()
	if folding.all == nil {
		return false
	}
	f, first := add(folding.all, msg)
	if first {
		folding.order = append(folding.order, f)
	}
	return !first
}
