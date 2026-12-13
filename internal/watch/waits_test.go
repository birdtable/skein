package watch

import (
	"testing"
	"time"
)

// A waited run's marks are kept for CIWindow from its end and no longer: a
// round that reads no forge, or cannot, never tells it again, and an older
// mark is dropped.
//
// What it costs when this fails: a waiter is told of its run's end twice, or
// the ledger keeps every run's mark for good.
func TestAWaitedRunsMarkIsKeptForTheWindow(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	key := Finding{Agent: "builder-2", Kind: CIWaited, Since: ended, Run: "acme/shop/101"}.Key() + "|builder-2"
	if !ciKept(key, ended.Add(CIWindow-time.Second)) || ciKept(key, ended.Add(CIWindow)) {
		t.Errorf("%s is kept outside the window or dropped inside it", key)
	}
	if ciKept(Finding{Agent: "builder-2", Kind: Question, Since: ended}.Key()+"|x", ended) {
		t.Error("a question's mark is kept as a CI run's")
	}
}
