package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// goTaskVars are the variables go-task sets itself, which no vars block names.
func goTaskVars() []string {
	return []string{"ITEM", "KEY", "CLI_ARGS", "TASK", "ROOT_DIR", "TASKFILE_DIR", "USER_WORKING_DIR", "TASK_EXE"}
}

// passedIn is, by task, the variables its callers hand it rather than its own
// vars: member runs the CMD each member passes.
func passedIn() map[string][]string {
	return map[string][]string{"member": {"CMD"}}
}

// topVar is a two-space key in a top-level block: a global var, or a key of an
// anchored block such as x-tools.
var topVar = regexp.MustCompile(`^  ([A-Z][A-Z0-9_]*):`)

// taskHead is a task's name line; anchorVars a task's vars given as an anchor
// (vars: *tools); taskVar a key of a task's own vars block.
var (
	taskHead   = regexp.MustCompile(`(?m)^  ([a-z0-9-]+):\n`)
	anchorVars = regexp.MustCompile(`(?m)^    vars: \*(\w+)`)
	taskVar    = regexp.MustCompile(`^      ([A-Z][A-Z0-9_]*):`)
)

// commandVar is a {{.X}} where the shell takes it as the program to run: at the
// start of a command, after an operator, a brace or a keyword, past any NAME=value
// before it. An empty X there runs the word after it as the program.
var commandVar = regexp.MustCompile(`(?m)(?:^|&&|\|\||;|\||\(|\{ |\bthen |\bdo |CMD: '|CMD: >-\n|- ')\s*(?:[A-Z_]+=\S*\s+)*\{\{\.([A-Z][A-Z0-9_]*)\}\}`)

// emptyCommandVars is each "<task> <var>" in text, a Taskfile, where a task's cmds
// run {{.X}} as a program and neither the global vars, the task's own vars (an
// anchor such as *tools, or a vars block), go-task nor its callers set X.
func emptyCommandVars(text string) []string {
	globals, anchors := map[string]bool{}, map[string]map[string]bool{}
	block, anchor := "", ""
	lines := strings.SplitSeq(text, "\n")
	for l := range lines {
		if l == "tasks:" {
			break
		}
		if l != "" && l[0] != ' ' && l[0] != '#' {
			block, _, _ = strings.Cut(l, ":")
			anchor = ""
			if _, a, ok := strings.Cut(l, "&"); ok {
				anchor = strings.Fields(a)[0]
				anchors[anchor] = map[string]bool{}
			}
			continue
		}
		if m := topVar.FindStringSubmatch(l); m != nil {
			switch {
			case block == "vars":
				globals[m[1]] = true
			case anchor != "":
				anchors[anchor][m[1]] = true
			}
		}
	}
	_, body, _ := strings.Cut(text, "\ntasks:\n")
	var out []string
	names, chunks := taskHead.FindAllStringSubmatch(body, -1), taskHead.Split(body, -1)[1:]
	for i, chunk := range chunks {
		name := names[i][1]
		own := map[string]bool{}
		for _, m := range anchorVars.FindAllStringSubmatch(chunk, -1) {
			for v := range anchors[m[1]] {
				own[v] = true
			}
		}
		if _, vars, ok := strings.Cut(chunk, "    vars:\n"); ok {
			for l := range strings.SplitSeq(vars, "\n") {
				if !strings.HasPrefix(l, "      ") {
					break
				}
				if m := taskVar.FindStringSubmatch(l); m != nil {
					own[m[1]] = true
				}
			}
		}
		_, cmds, ok := strings.Cut(chunk, "    cmds:")
		if !ok {
			continue
		}
		for _, m := range commandVar.FindAllStringSubmatch(cmds, -1) {
			v := m[1]
			if globals[v] || own[v] || slices.Contains(goTaskVars(), v) || slices.Contains(passedIn()[name], v) {
				continue
			}
			out = append(out, name+" "+v)
		}
	}
	return out
}

// Test (#3450, 25q's Mac proof): no task runs a variable it never sets as its
// program. race3 ran {{.HATCH}} tests with no tools vars, so HATCH was empty, the
// shell ran "tests", exit 127, and the race on three packages never ran while its
// member said only that it was red. The control is the same Taskfile with race3's
// vars taken off, which the scan must name.
//
// What it costs when this fails: a member's program is empty, the member runs
// nothing, and a proof reads a gate that never ran.
func TestNoTaskRunsAVariableItNeverSets(t *testing.T) {
	t.Parallel()
	text := read(t, "Taskfile.yml")
	if got := emptyCommandVars(text); len(got) > 0 {
		t.Errorf("tasks run an unset variable as their program (give each the vars it runs, as *tools):\n%s", strings.Join(got, "\n"))
	}
	i := strings.Index(text, "  race3:\n")
	if i < 0 {
		t.Fatal("the Taskfile has no race3: update the control")
	}
	cut := text[:i] + strings.Replace(text[i:], "    vars: *tools\n", "", 1)
	if cut == text {
		t.Fatal("race3 has no vars: *tools for the control to take off: update the control")
	}
	if got := emptyCommandVars(cut); !slices.Contains(got, "race3 HATCH") {
		t.Errorf("race3 without its tools vars was not named, so the scan cannot see the fault: %q", got)
	}
}
