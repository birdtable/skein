package repo

// One set of golden files serves every system, so none may hold a path as
// Windows writes it: a golden written there and committed is red everywhere
// else, and a scrub that misses a '\' can be hidden by writing it in.

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// backslashPath is a '\' between the parts of a path: a name, a drive's colon
// or a closing bracket before it and a name after.
var backslashPath = regexp.MustCompile(`[\w.:~})>-]\\+[\w.~$-]+`)

// byteEscape is a byte spelled out, as a widget's golden holds a colour's.
var byteEscape = regexp.MustCompile(`[\\]x[0-9a-fA-F]{2}`)

// goldenStrings is each text a golden holds: a JSON file's strings decoded,
// the JSON a string holds decoded in turn, so an escape is never read as a
// separator; any other file as it is.
func goldenStrings(text string) []string {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return []string{text}
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if t := strings.TrimSpace(v); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
				out = append(out, goldenStrings(v)...)
				return
			}
			out = append(out, v)
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for k, e := range v {
				out = append(out, k)
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

func backslashPaths(text string) []string {
	var found []string
	for _, s := range goldenStrings(text) {
		found = append(found, backslashPath.FindAllString(byteEscape.ReplaceAllString(s, " "), -1)...)
	}
	return found
}

func TestTheGoldenPathCheckReadsEscapes(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"a text golden":      `scratch  /state\skein\agents`,
		"after a colon":      `:\acme`,
		"a JSON string":      `{"cwd":"/data\\skein"}`,
		"JSON inside JSON":   `{"stdout":"{\"watchPaths\":[\"/state\\\\skein\"]}\n"}`,
		"a key of an object": `{"/data\\skein":1}`,
	} {
		if len(backslashPaths(text)) == 0 {
			t.Errorf("%s passed: %s", name, text)
		}
	}
	for name, text := range map[string]string{
		"a newline and a quote": `{"stdout":"{\"reason\":\"one\\ntwo \\\"text\\\"\"}\n"}`,
		"a shell's line end":    "go test \\\n  ./...",
		"a byte spelled out":    `"bold\x1b[1m"`,
		"slashes":               `{"cwd":"/data/skein"}`,
	} {
		if got := backslashPaths(text); len(got) != 0 {
			t.Errorf("%s was refused: %q", name, got)
		}
	}
}

func TestNoGoldenHoldsABackslashPath(t *testing.T) {
	t.Parallel()
	read := 0
	for name, f := range repoTree(t) {
		if !strings.Contains("/"+name, "/testdata/golden") {
			continue
		}
		read++
		if got := backslashPaths(string(f.Data)); len(got) != 0 {
			t.Errorf("%s holds a path with '\\', which only Windows prints: scrub it to '/' in the test that writes it: %q", name, got)
		}
	}
	if read == 0 {
		t.Fatal("no golden file read")
	}
}
