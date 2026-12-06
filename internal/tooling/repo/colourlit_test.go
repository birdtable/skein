package repo

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// #3460: skein's look is decided in one place, its style layer
// internal/surfaces/cli/ui. A colour written as a literal ("#22d3ee") or a
// terminal escape typed as a string stands nowhere else in the Go skein
// ships: a command paints through the session's theme, and the terminal app
// through the tones cli/ui's theme gives it. The test tooling, which reads
// pictures back, is outside the rule, and so is the web page, which keeps
// its own tokens in site/.
//
// What it costs when this fails: a colour picked in a command drifts from
// the theme, and the plain output (a pipe, NO_COLOR) carries an escape.
func TestNoColourLiteralStandsOutsideTheStyleLayer(t *testing.T) {
	t.Parallel()
	var found []string
	for _, rel := range filesIn(t, colourRuled) {
		found = append(found, colourLiterals(rel, string(repoTree(t)[rel].Data))...)
	}
	if len(found) > 0 {
		t.Errorf("a colour or an escape outside internal/surfaces/cli/ui: name it in the theme there and paint through the session\n%s",
			strings.Join(found, "\n"))
	}
	// the scan's own control: a literal and an escape in a command are found,
	// and the style layer's own are not looked at
	planted := "package cmd\n\nvar c = \"#22d3ee\"\nvar e = \"\\x1b[1m\"\n"
	if got := colourLiterals("internal/cli/cmd/x.go", planted); len(got) != 2 {
		t.Errorf("a planted colour and escape in a command were found as %v", got)
	}
	if colourRuled("internal/surfaces/cli/ui/look.go") || !colourRuled("internal/cli/cmd/x.go") {
		t.Error("the rule's scope is not the Go outside the style layer")
	}
}

// colourRuled is a Go file skein ships that is not its style layer's.
func colourRuled(rel string) bool {
	return goSource(rel) && !strings.HasPrefix(rel, "internal/surfaces/cli/ui/") && !strings.HasPrefix(rel, "internal/tooling/")
}

var (
	hexColour = regexp.MustCompile(`"#[0-9a-fA-F]{6}"|"#[0-9a-fA-F]{3}"`)
	escape    = regexp.MustCompile(`\\x1[bB]\[|\\033\[|\\u001[bB]\[|\\e\[`)
)

// colourLiterals is each line of src that types a colour or an escape, as
// "file:line: text".
func colourLiterals(rel, src string) []string {
	var out []string
	for i, line := range strings.Split(src, "\n") {
		if hexColour.MatchString(line) || escape.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.TrimSpace(line)))
		}
	}
	return out
}
