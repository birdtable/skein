package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// skein ci wait refuses what was typed wrong as usage, and a build with no
// forge as not ready, before it waits: neither ends as a red run does.
//
// What it costs when this fails: an agent reads its own typo as a red run.
func TestCIWaitSaysWhatStopsItBeforeItWaits(t *testing.T) { //nolint:paralleltest // serial: capture takes the package's console
	for _, c := range []struct {
		repo, want string
		code       int
	}{
		{"shop", "owner/name", ending.Code(ending.Usage)},
		{"acme/shop", "reads no forge", ending.Code(ending.NotReady)},
	} {
		out, code := capture(t, func() int {
			return CIWait(t.Context(), CIWaitOptions{Repo: c.repo, IDs: []string{"7"}, Timeout: time.Minute})
		})
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %d: %q", c.repo, code, c.code, out)
		}
	}
}
