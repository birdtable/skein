package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The image a drain links the engine in is the one the release's workflow
// names, whole with its digest; a workflow that names none, or two, is red
// with nothing printed.
//
// What it costs when this fails: a drain links the engine in another image
// than the release, and an engine that can't be linked there reaches the tag.
func TestTheEngineImageIsTheOneTheWorkflowNames(t *testing.T) {
	t.Parallel()
	const image = "example.com/deps:noble@sha256:0a1b"
	line := "      engine-image: " + image + "\n"
	for name, c := range map[string]struct {
		text, want string
		code       int
	}{
		"one":                {"    with:\n" + line + "      other: x\n", image + "\n", 0},
		"quoted, with a why": {"    with:\n      engine-image: '" + image + "' # as the release\n", image + "\n", 0},
		"none":               {"    with:\n      # engine-image: " + image + "\n", "", 1},
		"empty":              {"    with:\n      engine-image:\n      other: x\n", "", 1},
		"two":                {line + line, "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(isolate.TempDir(t), "release.yml")
			if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
				t.Fatal(err)
			}
			var o, e bytes.Buffer
			if code := run([]string{"engine-image", file}, &o, &e); code != c.code || o.String() != c.want || (e.Len() > 0) != (c.code != 0) {
				t.Errorf("engine-image ended %d with %q (%s), want %d with %q", code, o.String(), e.String(), c.code, c.want)
			}
		})
	}
	var o, e bytes.Buffer
	if code := run([]string{"engine-image", filepath.Join(root(t), ".github", "workflows", "release.yml")}, &o, &e); code != 0 || !strings.Contains(o.String(), "@sha256:") {
		t.Errorf("release.yml's engine-image ended %d with %q (%s), want an image by its digest", code, o.String(), e.String())
	}
}
