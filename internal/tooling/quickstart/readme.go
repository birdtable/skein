package main

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// A step is one line of the README's quick start: the words after
// "$ skein", without their comment, and the lines the README shows it
// printing.
type step struct {
	text  string
	args  []string
	shown []string
}

var (
	comment   = regexp.MustCompile(`\s+#\s.*$`)
	repoKey   = regexp.MustCompile(`\brepo\s*=\s*"([^"]+)"`)
	projectIs = regexp.MustCompile(`(?m)^project\s*=\s*"([^"]+)"`)
)

// quickStart is the README's Quick start section: its roster, the toml
// block, and its steps, the console block.
func quickStart(readme string) (roster string, steps []step, err error) {
	i := strings.Index(readme, "\n## Quick start\n")
	if i < 0 {
		return "", nil, errors.New("the README has no Quick start section")
	}
	sec := readme[i+1:]
	if j := strings.Index(sec[3:], "\n## "); j >= 0 {
		sec = sec[:j+3]
	}
	roster, ok := block(sec, "toml")
	if !ok {
		return "", nil, errors.New("the Quick start has no toml block")
	}
	console, ok := block(sec, "console")
	if !ok {
		return "", nil, errors.New("the Quick start has no console block")
	}
	for line := range strings.SplitSeq(console, "\n") {
		switch {
		case strings.HasPrefix(line, "$ skein "):
			text := strings.TrimSpace(comment.ReplaceAllString(strings.TrimPrefix(line, "$ skein "), ""))
			steps = append(steps, step{text: text, args: strings.Fields(text)})
		case strings.TrimSpace(line) != "" && len(steps) > 0:
			steps[len(steps)-1].shown = append(steps[len(steps)-1].shown, strings.TrimRight(line, " "))
		}
	}
	if len(steps) == 0 {
		return "", nil, errors.New("the Quick start's console block has no $ skein line")
	}
	return roster, steps, nil
}

// block is the first fenced block of lang in s.
func block(s, lang string) (string, bool) {
	_, rest, ok := strings.Cut(s, "```"+lang+"\n")
	if !ok {
		return "", false
	}
	body, _, ok := strings.Cut(rest, "```")
	return body, ok
}

// unshown is each line the README shows a step printing that begins no line
// of what it printed, "" where each does: the README trims a line's end,
// never its start.
func unshown(s step, out string) []string {
	var missing []string
	for _, want := range s.shown {
		found := false
		for got := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(strings.TrimRight(got, " "), want) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, want)
		}
	}
	return missing
}

// repos is every repo the roster's agents name, once each, in order.
func repos(roster string) []string {
	var all []string
	for _, m := range repoKey.FindAllStringSubmatch(roster, -1) {
		if !slices.Contains(all, m[1]) {
			all = append(all, m[1])
		}
	}
	return all
}

// project is the roster's project name.
func project(roster string) string {
	m := projectIs.FindStringSubmatch(roster)
	if m == nil {
		return ""
	}
	return m[1]
}
