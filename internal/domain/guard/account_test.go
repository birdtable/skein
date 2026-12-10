package guard

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// Where no reader is declared for the start's home,
// a machine with no switcher or a home the switcher does not manage, the
// account guard does not apply and passes saying so, never an unread; a
// declared reader that cannot be read, cswap with no usage table, refuses
// ending failed and names the file. The two are not swapped.
//
// What it costs when this fails: every start on a machine with no switcher
// is refused as unread and nothing runs, or a switcher whose usage is gone
// lets a start onto a spent account.
func TestTheAccountGuardDoesNotApplyWithNoReaderDeclared(t *testing.T) {
	ctx := context.Background()
	if v := guardAt(&account.Fake{Err: account.ErrNoSwitcher}, read).Check(ctx, pick(contract.Start{})); v.Refused || v.Unread || !v.NotApplicable ||
		v.Reason != contract.NoReader+" (no account switcher on this machine)" || v.Code() != 0 {
		t.Errorf("no switcher: %+v, want a pass, %q", v, contract.NoReader)
	}
	if v := guardAt(&account.Fake{Report: report(10)}, read).Check(ctx, pick(contract.Start{Account: "work-home"})); v.Refused || !v.NotApplicable || !strings.Contains(v.Reason, "work-home is not an account cswap manages") {
		t.Errorf("a home cswap does not manage: %+v", v)
	}
	gone := report(10)
	gone.Accounts[0].ReadAt, gone.Accounts[0].Why = nil, "the usage table could not be read (cache/usage.json)"
	v := guardAt(&account.Fake{Report: gone}, read).Check(ctx, pick(contract.Start{}))
	if !v.Refused || !v.Unread || v.NotApplicable || !strings.Contains(v.Reason, "cache/usage.json") || v.Code() != ending.Code(ending.Failed) {
		t.Errorf("a declared reader with no usage table: %+v, want unread, 69, naming cache/usage.json", v)
	}
	if v := guardAt(&account.Fake{Report: report(10)}, read).Check(ctx, pick(contract.Start{})); v.NotApplicable || v.Refused {
		t.Errorf("a declared reader with room: %+v, want a pass that applies", v)
	}
}
