package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// B-644, A-23 (#3537): gitleaks is pinned in tools/gitleaks.mod, and the Taskfile's gitleaks-bin
// builds that version, stamped, into the clone's .tools/bin, and the secrets members run that
// one. go tool would build it with no stamp, and `gitleaks version` would then disagree with the
// pin on every machine. The stamp is read from the modfile by go list, so the pin is written in
// one place; since 8.30 it lives in the version package.
//
// What it costs when this fails: the secrets members run a gitleaks that disagrees with its pin,
// or one from the PATH, and every full push fails at the gate for the one reason it was meant to
// remove.
func TestTheGitleaksPinAndItsInstallLineAgree(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if toolPin(t, root, "gitleaks", "github.com/zricethezav/gitleaks/v8") == "" {
		t.Fatal("tools/gitleaks.mod pins no gitleaks")
	}
	b, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	tf := string(b)
	if !strings.Contains(tf, "\n  GITLEAKS: '{{.ROOT}}/.tools/bin/gitleaks{{exeExt}}'\n") {
		t.Error("GITLEAKS is not the clone's .tools/bin/gitleaks, so a run may touch the machine's own")
	}
	task := regexp.MustCompile(`(?s)\n  gitleaks-bin:\n.*?\n  [a-z-]+:\n`).FindString(tf)
	for _, want := range []string{
		`V: {sh: 'go -C {{.ROOT}} list -modfile=tools/gitleaks.mod -m -f "{{"{{"}}.Version{{"}}"}}" github.com/zricethezav/gitleaks/v8'}`,
		`go build -modfile=tools/gitleaks.mod -trimpath -ldflags "-X=github.com/zricethezav/gitleaks/v8/version.Version={{trimPrefix "v" .V}}" -o {{.GITLEAKS}} github.com/zricethezav/gitleaks/v8`,
		"sources: [tools/gitleaks.mod, tools/gitleaks.sum]",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("gitleaks-bin does not build tools/gitleaks.mod's gitleaks with its version stamped: no %s", want)
		}
	}
	// every secrets member runs the built copy, never whatever is first on the PATH
	for l := range strings.SplitSeq(tf, "\n") {
		if strings.Contains(l, "secrets") && strings.Contains(l, "{{.HATCH}} secrets") {
			for _, part := range strings.Split(l, "{{.HATCH}} secrets")[1:] {
				if !strings.Contains(part, "--gitleaks {{.GITLEAKS}}") {
					t.Errorf("a hatch secrets line runs a gitleaks other than the clone's pinned copy: %s", strings.TrimSpace(l))
				}
			}
		}
	}
}
