package isolate

import (
	_ "embed" // the app's layout
	"path/filepath"
	"strings"
	"testing"
)

// app is where a macOS archive holds each program a person is shown: the name
// its link at the archive's top has, and the file the link leads to, as
// go-nameplate packs them.
//
//go:embed testdata/app.txt
var app string

// InApp is the file a macOS archive holds the program typed by name in, from
// the folder the archive is unpacked in, where a link by that name leads to it.
func InApp(t testing.TB, name string) string {
	t.Helper()
	for line := range strings.Lines(app) {
		if typed, file, _ := strings.Cut(strings.TrimSpace(line), " "); typed == name {
			return filepath.FromSlash(strings.TrimSpace(file))
		}
	}
	t.Fatalf("no macOS archive holds %s in its app", name)
	return ""
}
