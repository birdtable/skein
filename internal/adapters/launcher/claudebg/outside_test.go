package claudebg

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The claude --bg launcher runs nothing, so what else it holds is
// unread, with that reason, never an empty list.
//
// What it costs when this fails: status says the machine holds no session
// skein did not start, from a launcher that never looked.
func TestOutside(t *testing.T) {
	got, err := (&Launcher{}).Outside(context.Background(), "acme")
	if got != nil || !errors.Is(err, spec.ErrOutsideUnread) || !strings.Contains(err.Error(), "would run nothing") {
		t.Errorf("Outside = %v, %v", got, err)
	}
}
