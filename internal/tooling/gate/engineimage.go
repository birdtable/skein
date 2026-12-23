package main

import (
	"os"
	"regexp"
)

// imageLine is the setting of a workflow's call that names the image an
// engine for Linux is linked in, with what may follow it on its line.
var imageLine = regexp.MustCompile(`(?m)^ +engine-image: +["']?([^\s"'#]+)["']?[ \t]*(?:#.*)?\r?$`)

// engineImage prints the image the workflow file names as its engine-image.
// A file that names none, or more than one, is red: a link in an image picked
// for it, or in none, says nothing of the release's.
func engineImage(workflow string, o, e *lines) int {
	b, err := os.ReadFile(workflow) //nolint:gosec // the workflow the task names
	if err != nil {
		e.f("engine-image: %v\n", err)
		return 1
	}
	named := imageLine.FindAllStringSubmatch(string(b), -1)
	if len(named) != 1 {
		e.f("engine-image: %s names %d images as its engine-image, want one\n", workflow, len(named))
		return 1
	}
	o.f("%s\n", named[0][1])
	return 0
}
