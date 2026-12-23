package plan_test

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/plan"
)

// The words say the request's age, and what the roster's
// standdown_unread_after leaves a person: a park once it is old, a park
// now, or only the hook's read where the key is never. A request with no
// time on it has no age, and is never called old.
//
// What it costs when this fails: a person reads "unread" and not the one
// command that ends it, or a park the guard then refuses.
func TestTheUnreadWordsNameTheAgeAndTheKey(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		key  string
		ago  time.Duration
		want []string
	}{
		{"", 3 * time.Minute, []string{"stand-down asked 3m0s ago, unread by the hook", "skein agent pause builder --apply closes it at its prompt once it is 10m0s old (standdown_unread_after)"}},
		{"", 15 * time.Minute, []string{"stand-down asked 15m0s ago, unread by the hook", "past standdown_unread_after (10m0s): skein agent pause builder --apply closes it"}},
		{"never", 15 * time.Minute, []string{"stand-down asked 15m0s ago", "standdown_unread_after is never, so only its hook reading it ends it"}},
		{"", -1, []string{"a time not recorded", "skein agent pause builder --apply is refused until it is read"}},
	} {
		src := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"
		if c.key != "" {
			src += "standdown_unread_after = \"" + c.key + "\"\n"
		}
		f, err := formation.Parse("skein.toml", []byte(src+"\n[[agent]]\nname = \"builder\"\nrole = \"builder\"\nrepo = \"acme/shop\"\nworktree = \"builder\"\n"))
		if err != nil {
			t.Fatal(err)
		}
		asked := now.Add(-c.ago)
		if c.ago < 0 {
			asked = time.Time{}
		}
		got := plan.UnreadWords(f, "builder", asked, now)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%q, %s ago: %q does not say %q", c.key, c.ago, got, w)
			}
		}
	}
}
