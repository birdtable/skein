package words

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A reading becomes one finding text: none when
// usable, "no access" in the tool's words when missing, "access not read"
// when it could not be read, which blocks as missing does. A
// secret's shape in the tool's words is redacted. Whom it blocks is
// every agent of the project when it is all of them, else each by name.
//
// What it costs when this fails: doctor and the plan word one missing login
// two ways, an unread one reads as fine, or a token reaches the terminal.
func TestAReadingIsOneFindingText(t *testing.T) {
	if _, missing := Of(access.Access{Check: access.Git, Of: "me/acme", Got: spec.Yes}); missing {
		t.Error("a usable access is a finding")
	}
	f, missing := Of(access.Access{Check: access.Git, Of: "me/acme", Got: spec.No, Detail: " ls-remote: Authentication failed ", Where: "the machine's git credential helper (osxkeychain) for github.com"})
	if want := "git: me/acme: no access (ls-remote: Authentication failed); where it's set: the machine's git credential helper (osxkeychain) for github.com"; !missing || f.Line() != want {
		t.Errorf("missing:\n%s\nwant\n%s", f.Line(), want)
	}
	f, missing = Of(access.Access{Check: access.Git, Of: "me/acme", Detail: "ls-remote did not answer within 15s"})
	if want := "git: me/acme: access not read (ls-remote did not answer within 15s)"; !missing || f.Line() != want {
		t.Errorf("unread: %s", f.Line())
	}
	token := "ghp_" + strings.Repeat("a1B2", 9)
	if f, _ = Of(access.Access{Check: access.Git, Of: "me/acme", Got: spec.No, Detail: "https://" + token + "@github.com"}); strings.Contains(f.Line(), token) {
		t.Errorf("a token is in the finding: %s", f.Line())
	}
	f.Blocks = []string{"hub", "builder-1", "builder-2"}
	if got := f.BlocksLine("acme", 3); got != "blocks: every agent of acme (3)" {
		t.Errorf("all: %s", got)
	}
	if got := f.BlocksLine("acme", 5); got != "blocks: hub, builder-1, builder-2 (3)" {
		t.Errorf("some: %s", got)
	}
	if got := (contract.Finding{}).BlocksLine("acme", 5); got != "" {
		t.Errorf("none: %s", got)
	}
}
