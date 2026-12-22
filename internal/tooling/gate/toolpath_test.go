package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A member's command goes to a shell, and where go tool -n names a tool on
// Windows the path holds backslashes, which the shell eats unless it is quoted.
//
// What it costs when this fails: no push from a Windows machine gets past the
// hook, which says the tool is not found.
func TestAMemberQuotesTheToolItRuns(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	tools := regexp.MustCompile(`(\w+): \{sh: '[^']*tool -n `).FindAllStringSubmatch(string(body), -1)
	if len(tools) == 0 {
		t.Fatal("no variable of the Taskfile takes its path from go tool -n")
	}
	for _, v := range tools {
		for _, l := range regexp.MustCompile(`CMD: '\{\{\.`+v[1]+`\}\}[^\n]*`).FindAllString(string(body), -1) {
			t.Errorf("a tool's path goes to the shell unquoted: %s", l)
		}
	}
}
