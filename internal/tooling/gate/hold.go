package main

import (
	"strings"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// hold prints the hold set (#2171, ruling 82), what the frozen page keeps: each
// members row with a hold, as "<id> (<hold>) on <engines>", in one line that
// task verify prints first. internal/tooling/testsel's TestHoldSet holds the
// rows to the files on disk.
func hold(members string, o, e *lines) int {
	rows, err := gatefile.Read(members, "members")
	if err != nil {
		e.f("gate hold: %v\n", err)
		return 2
	}
	var set []string
	for _, r := range rows {
		if h := r.List("hold"); h != nil {
			set = append(set, r.Str("id")+" ("+strings.Join(h, ", ")+") on "+strings.Join(r.List("engines"), ", "))
		}
	}
	if len(set) == 0 {
		e.f("gate hold: %s names no hold set\n", members)
		return 1
	}
	o.f("hold set: %s\n", strings.Join(set, "; "))
	if o.err != nil {
		return 2
	}
	return 0
}
