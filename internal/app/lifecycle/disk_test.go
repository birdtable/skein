package lifecycle

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The disk guard a start asks is the start checks' own, under its name, over the limits and
// the reading it is handed.
func TestTheDiskGuardIsR4s(t *testing.T) {
	n := int64(30 << 30)
	read := func() spec.DiskReading { return spec.DiskReading{Path: "/state", Free: &n} }
	name, g := DiskGuard(&spec.DiskLimits{Available: spec.Size{Text: "40G", Bytes: 40 << 30, OK: true}}, read)
	if v := g.Check(context.Background(), contract.Start{}); name != guard.NameDisk || !v.Refused || !strings.Contains(v.Reason, "disk below floor: 30 GiB free on /state") {
		t.Errorf("%s %+v", name, v)
	}
	if _, g := DiskGuard(nil, read); g.Check(context.Background(), contract.Start{}).Refused {
		t.Error("turned off, it refused")
	}
}
