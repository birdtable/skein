package repo

// #2411: a page's examples are the shapes a person copies, so every fenced
// toml or json example on the templates page parses.

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// examplePage is the page whose examples are held to parse: the roster
// page, whose examples a person copies first.
const examplePage = "docs/roster.md"

// fence is a fenced block's opening line, with its language.
var fence = regexp.MustCompile("^```([a-z]*)\\s*$")

// exampleFaults is each fenced toml or json block of examplePage in files
// that does not parse, by its page and line.
func exampleFaults(files map[string][]byte) []string {
	var out []string
	for p, src := range files {
		if p != examplePage {
			continue
		}
		lang, start, body := "", 0, []string(nil)
		for i, line := range strings.Split(string(src), "\n") {
			if lang == "" {
				if m := fence.FindStringSubmatch(line); m != nil {
					lang, start, body = m[1], i+1, nil
					if lang == "" {
						lang = "-"
					}
				}
				continue
			}
			if !strings.HasPrefix(line, "```") {
				body = append(body, line)
				continue
			}
			if err := parseExample(lang, strings.Join(body, "\n")); err != nil {
				out = append(out, fmt.Sprintf("%s:%d: the %s example does not parse: %v", p, start, lang, err))
			}
			lang = ""
		}
	}
	slices.Sort(out)
	return out
}

// parseExample parses text as lang, for toml and json; any other fence is
// prose.
func parseExample(lang, text string) error {
	switch lang {
	case "toml":
		var v map[string]any
		return toml.Unmarshal([]byte(text), &v)
	case "json":
		var v any
		d := json.NewDecoder(strings.NewReader(text))
		for d.More() {
			if err := d.Decode(&v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Every fenced toml or json example on the roster page parses, and a
// page with a broken one is found.
//
// What it costs when this fails: a person copies an example that skein
// refuses.
func TestDesignExamples(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		files[p] = f.Data
	}
	if _, ok := files[examplePage]; !ok {
		t.Fatalf("%s is not in the tree", examplePage)
	}
	for _, f := range exampleFaults(files) {
		t.Error(f)
	}

	broken := maps.Clone(files)
	broken[examplePage] = []byte("# planted\n\n```toml\n[agents\n```\n\n```json\n{\"a\":}\n```\n")
	if got := exampleFaults(broken); len(got) != 2 {
		t.Errorf("a broken toml and a broken json example were found as %q", got)
	}
}
