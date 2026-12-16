package runcost

import (
	"bytes"
	"strings"
	"testing"
)

func TestTraceSaysWhatItTimedOnlyWhenOn(t *testing.T) {
	t.Parallel()
	var off, on bytes.Buffer
	TraceTo(false, &off, "git status")()
	if off.Len() != 0 {
		t.Errorf("off, trace printed %q", off.String())
	}
	TraceTo(true, &on, "git status")()
	if got := on.String(); !strings.HasPrefix(got, "trace git status ") || !strings.HasSuffix(got, "\n") {
		t.Errorf("on, trace printed %q, want one line \"trace git status <elapsed>\"", got)
	}
}
