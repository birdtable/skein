package cmd

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestZZJobWaitSteps runs a job over and over beside the package's other
// tests, and says how long each step to its slot took.
func TestZZJobWaitSteps(t *testing.T) {
	end := time.Now().Add(75 * time.Second)
	n, over := 0, 0
	worst := map[string]time.Duration{}
	for time.Now().Before(end) {
		t.Run("", func(t *testing.T) {
			jobHome(t, "[jobs.check]\nslots = 1\ncommands = [\"Bash(make check*)\"]\n")
			d := envDirs(t)
			spec.Marks()
			out, code := capture(t, func() int { return Job(d, JobOptions{Name: "check", Argv: []string{"true"}}) })
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			m := spec.Marks()
			var say []string
			for i := 1; i < len(m); i++ {
				took := m[i].At.Sub(m[i-1].At)
				worst[m[i].Name] = max(worst[m[i].Name], took)
				say = append(say, fmt.Sprintf("%s %s", m[i].Name, took.Round(100*time.Microsecond)))
			}
			n++
			if all := m[len(m)-1].At.Sub(m[0].At); all > 150*time.Millisecond || strings.Contains(strings.Join(say, ","), "BUSY") {
				over++
				fmt.Fprintf(os.Stdout, "PROBE slow %s at %s: %s\n", all.Round(time.Millisecond), m[0].At.UTC().Format("15:04:05.000"), strings.Join(say, ", "))
			}
		})
		time.Sleep(5 * time.Millisecond)
	}
	var say []string
	for k, v := range worst {
		say = append(say, fmt.Sprintf("%s=%s", k, v.Round(100*time.Microsecond)))
	}
	slices.Sort(say)
	fmt.Fprintf(os.Stdout, "PROBE runs=%d over150ms=%d worst: %s\n", n, over, strings.Join(say, "; "))
}
