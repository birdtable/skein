package main

import (
	"path"
	"regexp"
	"strings"
)

// What the scan reads that is not Go: the program a Taskfile, or a script a task runs, builds. go
// build names it as -o says, and Windows starts no file whose name has no .exe.

var (
	// goBuilds opens a go build, or a go test -c, which builds one too.
	goBuilds = regexp.MustCompile(`\bgo\s+(?:-C\s+(?:` + shellWord + `)\s+)?(?:build|test)\s`)
	// buildOut is where -o puts what a command builds.
	buildOut = regexp.MustCompile(`\s--?o(?:=|\s+)(` + shellWord + `)`)
	// commandEnd is where a command ends: at the shell's next one, or at the next line of the YAML's.
	commandEnd = regexp.MustCompile(`&&|\|\||;|\s\|\s|\n\s*\n|\n\s*- |\n\s*[\w-]+:(?:\s|$)`)
	// variable is one in a name, the shell's or go-task's.
	variable = regexp.MustCompile(`\$\{?(\w+)\}?|\{\{\s*\.(\w+)\s*\}\}`)
	// exeNamed is a name with the system's own ending: go-task's word for it, or go's.
	exeNamed = regexp.MustCompile(`\bexeExt\b|\bGOEXE\b`)
)

// shellWord is one word of a command: a template and a quoted text are whole, spaces and all.
const shellWord = `(?:\{\{.*?\}\}|"(?:\{\{.*?\}\}|[^"])*"|'[^']*'|[^\s"'])+`

// recipeFile is whether p holds commands the gate's tasks run: a Taskfile, a shell script, or a
// program of a scripts folder.
func recipeFile(p string) bool {
	base := path.Base(p)
	return strings.HasPrefix(base, "Taskfile") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")) ||
		strings.HasSuffix(base, ".sh") || path.Base(path.Dir(p)) == "scripts" && !strings.HasSuffix(base, ".go")
}

// recipeHits is a hit for each program text builds under a name with no .exe of the system's: one
// that has neither exeExt nor GOEXE in it, nor in what the variable it is was given. A folder is
// none, since go names the program in it.
func recipeHits(table []osWord, text string) []osHit {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			lines[i] = "" // a comment builds nothing
		}
	}
	text = strings.Join(lines, "\n")
	var out []osHit
	for _, at := range goBuilds.FindAllStringIndex(text, -1) {
		command := text[at[0]:]
		if end := commandEnd.FindStringIndex(command); end != nil {
			command = command[:end[0]]
		}
		m := buildOut.FindStringSubmatch(command)
		if m == nil {
			continue
		}
		name := strings.Trim(m[1], `"'`)
		if strings.HasSuffix(name, "/") || ends(text, at[0], name) {
			continue
		}
		for _, w := range table {
			if w.match == "output" {
				out = append(out, osHit{w.id, m[1], strings.Count(text[:at[0]], "\n") + 1})
			}
		}
	}
	return out
}

// ends is whether name, at text[at:], has the system's ending: in itself, or in what one of its
// variables stands for there.
func ends(text string, at int, name string) bool {
	if exeNamed.MatchString(name) {
		return true
	}
	for _, v := range variable.FindAllStringSubmatch(name, -1) {
		if v[1] != "" && shellEnds(text[:at], v[1]) || v[2] != "" && taskEnds(text, v[2]) {
			return true
		}
	}
	return false
}

// shellEnds is whether the last value the shell gave v in before has the ending.
func shellEnds(before, v string) bool {
	set := regexp.MustCompile(`(?:^|[\s;(&])`+v+`=(\$\([^\n]*?\)(?:\s|;|$)|`+shellWord+`)`).FindAllStringSubmatch(before, -1)
	return len(set) > 0 && exeNamed.MatchString(set[len(set)-1][1])
}

// taskEnds is whether every value the Taskfile gives v has the ending.
func taskEnds(text, v string) bool {
	set := regexp.MustCompile(`(?m)^\s+`+v+`:[ \t]*(\S.*)$`).FindAllStringSubmatch(text, -1)
	for _, s := range set {
		if !exeNamed.MatchString(s[1]) {
			return false
		}
	}
	return len(set) > 0
}
