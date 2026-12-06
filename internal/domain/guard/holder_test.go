package guard

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// A start that resumes a session another live process holds is
// refused, naming the process; a fresh start, a session nobody else holds,
// and no session pass; records that could not be read refuse as unread:
// it fails closed.
//
// What it costs when this fails: two claudes append to one transcript, and
// neither the plan nor status says so.
func TestAResumeOfASessionAnotherProcessHoldsIsRefused(t *testing.T) {
	const sid = "e3fa3966-0000-4000-8000-000000000000"
	at := time.Date(2026, 10, 24, 19, 17, 0, 0, time.UTC)
	ctx := context.Background()
	v := Holder{}.Check(ctx, contract.Start{Resume: true, Session: sid, Holders: []contract.Held{{PID: 25534, Started: at}}})
	if !v.Refused || v.Unread || v.Code() != ending.Code(ending.Refused) || !strings.Contains(v.Reason, "session e3fa3966 is already held by pid 25534 (started 19:17Z), resumed by hand") {
		t.Errorf("held: %+v", v)
	}
	for name, s := range map[string]contract.Start{
		"a fresh start":    {Session: sid, Holders: []contract.Held{{PID: 1}}},
		"no session":       {Resume: true, Holders: []contract.Held{{PID: 1}}},
		"no other process": {Resume: true, Session: sid},
	} {
		if v := (Holder{}).Check(ctx, s); v.Refused {
			t.Errorf("%s: %+v", name, v)
		}
	}
	v = Holder{}.Check(ctx, contract.Start{Resume: true, Session: sid, HoldersUnread: "claude agents --json: exit 1"})
	if !v.Refused || !v.Unread || v.Code() != ending.Code(ending.Failed) || !strings.Contains(v.Reason, "exit 1") {
		t.Errorf("unread: %+v", v)
	}
}
