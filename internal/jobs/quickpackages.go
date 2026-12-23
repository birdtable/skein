package jobs

// quick_packages, a job's quick runs as v0.5 counted them: read until v0.7,
// when this file goes with roster.Job's QuickPackages. A job's quick and
// quick_except say the same as rules, and name no tool here.

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
)

// goTestValueFlags are the go test flags that take their value as the next
// word when it is not written -flag=value.
var goTestValueFlags = map[string]bool{ //nolint:gochecknoglobals // a read-only table
	"-run": true, "-skip": true, "-count": true, "-timeout": true, "-p": true, "-parallel": true,
	"-cpu": true, "-tags": true, "-ldflags": true, "-gcflags": true, "-shuffle": true, "-bench": true,
	"-benchtime": true, "-coverprofile": true, "-covermode": true, "-coverpkg": true, "-o": true,
	"-vet": true, "-overlay": true, "-modfile": true, "-json": false, "-exec": true,
}

// quickByCount is whether argv is a go test of at most j.QuickPackages named
// packages, with no pattern that reaches the whole tree (./...), no -race, no
// -fuzz and no -bench. 0 is no quick run.
func quickByCount(j roster.Job, argv []string) bool {
	if j.QuickPackages < 1 {
		return false
	}
	words := argv
	for len(words) > 0 && strings.Contains(words[0], "=") { // env-style NAME=value prefixes
		words = words[1:]
	}
	if len(words) < 2 || !strings.HasSuffix(words[0], "go") || words[1] != "test" {
		return false
	}
	pkgs := 0
	rest := words[2:]
	for i := 0; i < len(rest); i++ {
		w := rest[i]
		switch {
		case w == "-args" || w == "--":
			return pkgs >= 1 && pkgs <= j.QuickPackages
		case strings.HasPrefix(w, "-"):
			name, _, hasValue := strings.Cut(w, "=")
			switch name {
			case "-race", "-fuzz", "-bench", "-cover", "-coverprofile":
				return false
			}
			if !hasValue && goTestValueFlags[name] {
				i++
			}
		case strings.Contains(w, "..."):
			return false
		default:
			pkgs++
		}
	}
	return pkgs >= 1 && pkgs <= j.QuickPackages
}
