package rostertree

import (
	"strings"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// [send] wait is how long send and release wait for the fleet's turn: 30s
// unset, what the roster says, and refused where it is not a time, never,
// or past what leaves the Engine's minute room to deliver.
//
// What it costs when this fails: a send under a busy round waits past the
// Engine's bound and its sender reads "has not said it is done", or a
// typo in the roster waits a default nobody chose.
func TestSendWaitIsTheRostersWithTheDefault(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		wait string
		want time.Duration
	}{
		{"", domainroster.DefaultSendWait},
		{"10s", 10 * time.Second},
		{"45s", domainroster.MaxSendWait},
	} {
		src := base + builder
		if c.wait != "" {
			src = base + "[send]\nwait = \"" + c.wait + "\"\n" + builder
		}
		f, err := ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", c.wait, err)
		}
		if got := f.SendWait(); got != c.want {
			t.Errorf("[send] wait %q: %s, want %s", c.wait, got, c.want)
		}
	}
	for wait, says := range map[string]string{
		"soon":  "[send] wait",
		"never": "can't be never",
		"2m":    "is over 45s",
	} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[send]\nwait = \""+wait+"\"\n"+builder)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("[send] wait %q: %v, want it refused saying %q", wait, err, says)
		}
	}
}
