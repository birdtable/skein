package jobs

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A shell is one however it is named, as the push gate knows it: one that
// reads a script the hook can't see needs a slot, and a job's shell is read
// through for a run that takes a slot of its own.
//
// What it costs when this fails: a heavy run goes out with no slot, piped to
// BASH.exe, or waits for ever inside a job on the slot its wrapper holds.
func TestAShellIsKnownByAnyNameToTheJobs(t *testing.T) {
	t.Parallel()
	js := map[string]roster.Job{"tests": {Slots: 1, Commands: []string{"Bash(go test *)"}, Own: []string{"Bash(go tool -modfile=tools/task.mod task verify)"}}}
	for line, unseen := range map[string]bool{
		"cat run.sh | bash":                  true,
		"cat run.sh | BASH.exe":              true,
		`cat run.sh | 'C:\Git\bin\bash' -s`:  true,
		"cat run.sh | busybox.exe Ash":       true,
		"cat run.sh | sh /dev/stdin":         true,
		"cat run.sh | sh -- /dev/fd/0":       true,
		"cat run.sh | sh /dev/fd/3":          false,
		"cat run.sh | sh -- -s":              false,
		"cat run.sh | sh 'a b.sh'":           false,
		`cat run.sh | sh "$f"`:               false,
		"cat run.sh | $x/bash":               true,
		"bash.exe run.sh":                    false,
		"BASH --version":                     false,
		"cat run.sh | bashful":               false,
		"cat run.sh | busybox.exe grep -c x": false,
		"cat run.sh | bash --rcfile f":       true,
		"cat run.sh | bash -i --rcfile f":    true,
		"cat run.sh | bash +s a":             true,
		"cat run.sh | zsh +s a":              true,
		"cat run.sh | bash -eo pipefail":     true,
		"cat run.sh | bash -s -- --version":  true,
		"cat run.sh | bash -eo pipefail a":   false,
		`bash -c "ls || :"`:                  false,
		`bash -c "while :; do ls; done"`:     false,
	} {
		if got := Needs(js, line); (len(got) == 1 && got[0].Unseen) != unseen || (len(got) > 0) != unseen {
			t.Errorf("%q needs %+v, want an unseen script's slot %v", line, got, unseen)
		}
	}
	for _, line := range []string{
		"skein job check -- sh -c 'go tool -modfile=tools/task.mod task verify'",
		"skein job check -- bash -c 'cd x && go tool -modfile=tools/task.mod task verify'",
		"skein job check -- BASH.exe -ec 'go tool -modfile=tools/task.mod task verify'",
		"skein job check -- env X=1 go tool -modfile=tools/task.mod task verify",
	} {
		if part := wrapsOwn(js, line); part == "" {
			t.Errorf("%q: the run that takes its own slot was not seen", line)
		}
	}
	if part := wrapsOwn(js, "skein job check -- bash -c 'echo task verify'"); part != "" {
		t.Errorf("a run that takes no slot of its own was held: %q", part)
	}
}

// A shell given its script by -c reads none from its standard input, whatever
// commands the script has, the empty command : among them.
//
// What it costs when this fails: a light script takes a heavy job's slot, or
// waits for one.
func TestAScriptsOwnCommandsAreNotTakenForItsInput(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"ls || :", "while :; do ls; done", ":"} {
		if unseenShell([]string{"bash", "-c", script}) {
			t.Errorf("bash -c %q is taken for a shell that reads its input", script)
		}
	}
	if !unseenShell([]string{"bash"}) {
		t.Error("a bare bash is not seen to read its input")
	}
}
