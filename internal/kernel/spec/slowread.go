package spec

import (
	"fmt"
	"time"
)

// SlowRead is a read that ran past its bound and was left: what it says is
// the bound alone, and Took, how long the reader waited, goes to the ledger
// so a slow machine's numbers can be read after the refusal.
type SlowRead struct {
	Took  time.Duration
	Bound time.Duration
}

func (e *SlowRead) Error() string { return fmt.Sprintf("took longer than %s to read", e.Bound) }
